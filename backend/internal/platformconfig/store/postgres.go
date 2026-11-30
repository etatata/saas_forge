package platformstore

import (
	"context"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"saasforge.local/backend/internal/platformconfig"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type postgresManagerDB interface {
	Begin(context.Context) (pgx.Tx, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// PostgresManager persists the configuration lifecycle in the canonical
// platform_config_* tables. The registry remains the validation and redaction
// boundary for every value crossing this adapter.
type PostgresManager struct {
	aiCipher        cipher.AEAD
	aiProbe         func(context.Context, string, string) error
	hasProjectFiles func(context.Context, pgx.Tx) (bool, error)
	storage         storageAccess
	db              postgresManagerDB
	registry        *platformconfig.Registry
}

var _ platformconfig.Manager = (*PostgresManager)(nil)

// NewPostgresManager constructs the durable platform configuration manager.
// The database value must expose the pgx pool methods Begin, Query and
// QueryRow. A nil registry uses the default namespace registry.
func NewPostgresManager(db postgresManagerDB, registry *platformconfig.Registry) *PostgresManager {
	if registry == nil {
		registry = platformconfig.NewRegistry()
	}
	return &PostgresManager{db: db, registry: registry}
}

func (m *PostgresManager) Current(ctx context.Context, namespace string) (platformconfig.Version, bool, error) {
	if err := m.requireDatabase(); err != nil {
		return platformconfig.Version{}, false, err
	}
	if err := m.validateNamespace(namespace); err != nil {
		return platformconfig.Version{}, false, err
	}
	version, err := scanPostgresVersion(m.db.QueryRow(ctx, `
		SELECT v.namespace, v.revision, v.schema_version, v.state, v.payload,
		       COALESCE(v.actor_id::text, ''), v.reason, v.idempotency_key,
		       v.created_at, v.published_at
		FROM platform_config_current c
		JOIN platform_config_versions v ON v.id = c.version_id
		WHERE c.namespace = $1`, namespace))
	if errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, false, nil
	}
	if err != nil {
		return platformconfig.Version{}, false, err
	}
	version, err = m.publicVersion(version)
	return version, err == nil, err
}

func (m *PostgresManager) History(ctx context.Context, namespace string) ([]platformconfig.Version, error) {
	if err := m.requireDatabase(); err != nil {
		return nil, err
	}
	if err := m.validateNamespace(namespace); err != nil {
		return nil, err
	}
	rows, err := m.db.Query(ctx, `
		SELECT namespace, revision, schema_version, state, payload,
		       COALESCE(actor_id::text, ''), reason, idempotency_key,
		       created_at, published_at
		FROM platform_config_versions
		WHERE namespace = $1
		ORDER BY revision DESC`, namespace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]platformconfig.Version, 0)
	for rows.Next() {
		version, err := scanPostgresVersion(rows)
		if err != nil {
			return nil, err
		}
		version, err = m.publicVersion(version)
		if err != nil {
			return nil, err
		}
		result = append(result, version)
	}
	return result, rows.Err()
}

func (m *PostgresManager) SaveDraft(ctx context.Context, namespace string, payload map[string]any, actorID, reason, idempotencyKey string) (platformconfig.Version, error) {
	if err := m.validatePayload(namespace, payload); err != nil {
		return platformconfig.Version{}, err
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return platformconfig.Version{}, platformconfig.ErrIdempotency
	}
	tx, err := m.begin(ctx)
	if err != nil {
		return platformconfig.Version{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockNamespace(ctx, tx, namespace); err != nil {
		return platformconfig.Version{}, err
	}
	version, err := scanPostgresVersion(tx.QueryRow(ctx, `
		SELECT namespace, revision, schema_version, state, payload,
		       COALESCE(actor_id::text, ''), reason, idempotency_key,
		       created_at, published_at
		FROM platform_config_versions
		WHERE namespace = $1 AND state = 'draft' AND idempotency_key = $2`, namespace, idempotencyKey))
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return platformconfig.Version{}, err
		}
		return m.publicVersion(version)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, err
	}
	var revision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(revision), 0) + 1 FROM platform_config_versions WHERE namespace = $1`, namespace).Scan(&revision); err != nil {
		return platformconfig.Version{}, err
	}
	if namespace == "storage" {
		payload, err = m.protectStorageDraft(ctx, tx, payload, revision)
		if err != nil {
			return platformconfig.Version{}, err
		}
	}
	var sealed []byte
	if platformconfig.AIProvider(namespace) != "" {
		sealed, err = m.sealAIDraft(ctx, tx, namespace, revision, payload)
		if err != nil {
			return platformconfig.Version{}, err
		}
		payload = map[string]any{"api_key": platformconfig.RedactedSecret}
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return platformconfig.Version{}, err
	}
	version, err = scanPostgresVersion(tx.QueryRow(ctx, `
		INSERT INTO platform_config_versions
			(namespace, revision, schema_version, state, payload, actor_id, reason, idempotency_key, ai_key_ciphertext)
		VALUES ($1, $2, $3, 'draft', $4::jsonb, NULLIF($5, '')::uuid, $6, $7,$8)
		RETURNING namespace, revision, schema_version, state, payload,
		          COALESCE(actor_id::text, ''), reason, idempotency_key,
		          created_at, published_at`, namespace, revision, m.registryVersion(namespace), rawPayload, actorID, reason, idempotencyKey, sealed))
	if err != nil {
		return platformconfig.Version{}, err
	}
	if namespace == "storage" {
		if err := storageAudit(ctx, tx, version.Revision, actorID, "draft", reason, "saved", idempotencyKey); err != nil {
			return platformconfig.Version{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return platformconfig.Version{}, err
	}
	return m.publicVersion(version)
}

func (m *PostgresManager) Publish(ctx context.Context, namespace string, draftRevision, expectedRevision int64, actorID, reason, idempotencyKey string) (platformconfig.Version, error) {
	if err := m.validateNamespace(namespace); err != nil {
		return platformconfig.Version{}, err
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return platformconfig.Version{}, platformconfig.ErrIdempotency
	}
	tx, err := m.begin(ctx)
	if err != nil {
		return platformconfig.Version{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockNamespace(ctx, tx, namespace); err != nil {
		return platformconfig.Version{}, err
	}
	version, err := scanPostgresVersion(tx.QueryRow(ctx, `
		SELECT namespace, revision, schema_version, state, payload,
		       COALESCE(actor_id::text, ''), reason, idempotency_key,
		       created_at, published_at
		FROM platform_config_versions
		WHERE namespace = $1 AND state = 'published' AND idempotency_key = $2`, namespace, idempotencyKey))
	if err == nil {
		if platformconfig.AIProvider(namespace) != "" {
			ok, err := aiReplay(ctx, tx, namespace, "publish", idempotencyKey, draftRevision, expectedRevision)
			if err != nil {
				return platformconfig.Version{}, err
			}
			if !ok {
				return platformconfig.Version{}, platformconfig.ErrIdempotency
			}
		}

		if namespace == "storage" {
			if err := checkStorageReplay(ctx, tx, draftRevision, expectedRevision, "publish", idempotencyKey); err != nil {
				return platformconfig.Version{}, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return platformconfig.Version{}, err
		}
		return m.publicVersion(version)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, err
	}
	var currentRevision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM platform_config_current WHERE namespace = $1), 0)`, namespace).Scan(&currentRevision); err != nil {
		return platformconfig.Version{}, err
	}
	if currentRevision != expectedRevision {
		return platformconfig.Version{}, fmt.Errorf("%w: expected %d current %d", platformconfig.ErrRevisionConflict, expectedRevision, currentRevision)
	}
	if platformconfig.AIProvider(namespace) != "" {
		var passed bool
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM platform_config_probes WHERE namespace=$1 AND revision=$2 AND status='passed')", namespace, draftRevision).Scan(&passed)
		if err != nil {
			return platformconfig.Version{}, err
		}
		if !passed {
			return platformconfig.Version{}, ErrAIUnverified
		}
	}
	if namespace == "storage" {
		if err := m.authorizeSwitch(ctx, tx, draftRevision, expectedRevision); err != nil {
			return platformconfig.Version{}, err
		}
	}

	version, err = scanPostgresVersion(tx.QueryRow(ctx, `
		UPDATE platform_config_versions
		SET state = 'published', actor_id = NULLIF($3, '')::uuid, reason = $4, idempotency_key = $5, published_at = now()
		WHERE namespace = $1 AND revision = $2 AND state = 'draft'
		RETURNING namespace, revision, schema_version, state, payload,
		          COALESCE(actor_id::text, ''), reason, idempotency_key,
		          created_at, published_at`, namespace, draftRevision, actorID, reason, idempotencyKey))
	if errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, platformconfig.ErrVersionNotFound
	}
	if err != nil {
		return platformconfig.Version{}, err
	}
	if err := setCurrentAndAudit(ctx, tx, version, actorID, "publish", reason, idempotencyKey); err != nil {
		return platformconfig.Version{}, err
	}
	if platformconfig.AIProvider(namespace) != "" {
		_, err := tx.Exec(ctx, `UPDATE platform_config_audit_events SET metadata=jsonb_build_object('target',$4::bigint,'expected',$5::bigint) WHERE namespace=$1 AND action=$2 AND idempotency_key=$3`, namespace, "publish", idempotencyKey, draftRevision, expectedRevision)
		if err != nil {
			return platformconfig.Version{}, err
		}
	}
	if namespace == "storage" {
		if err := recordStorageSwitch(ctx, tx, version.Revision, draftRevision, expectedRevision, "publish", idempotencyKey); err != nil {
			return platformconfig.Version{}, err
		}
	}
	if err := notifyRevision(ctx, tx, namespace, version.Revision); err != nil {
		return platformconfig.Version{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return platformconfig.Version{}, err
	}
	return m.publicVersion(version)
}

func (m *PostgresManager) Rollback(ctx context.Context, namespace string, targetRevision, expectedRevision int64, actorID, reason, idempotencyKey string) (platformconfig.Version, error) {
	if err := m.validateNamespace(namespace); err != nil {
		return platformconfig.Version{}, err
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return platformconfig.Version{}, platformconfig.ErrIdempotency
	}
	if platformconfig.AIProvider(namespace) != "" {
		replay, err := aiReplay(ctx, m.db, namespace, "rollback", idempotencyKey, targetRevision, expectedRevision)
		if err != nil {
			return platformconfig.Version{}, err
		}
		if !replay {
			err = m.ProbeAI(ctx, namespace, targetRevision)
		}
		if err != nil {
			return platformconfig.Version{}, err
		}
	}
	tx, err := m.begin(ctx)
	if err != nil {
		return platformconfig.Version{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockNamespace(ctx, tx, namespace); err != nil {
		return platformconfig.Version{}, err
	}
	version, err := scanPostgresVersion(tx.QueryRow(ctx, `
		SELECT namespace, revision, schema_version, state, payload,
		       COALESCE(actor_id::text, ''), reason, idempotency_key,
		       created_at, published_at
		FROM platform_config_versions
		WHERE namespace = $1 AND state = 'published' AND idempotency_key = $2`, namespace, idempotencyKey))
	if err == nil {
		if platformconfig.AIProvider(namespace) != "" {
			ok, err := aiReplay(ctx, tx, namespace, "rollback", idempotencyKey, targetRevision, expectedRevision)
			if err != nil {
				return platformconfig.Version{}, err
			}
			if !ok {
				return platformconfig.Version{}, platformconfig.ErrIdempotency
			}
		}

		if namespace == "storage" {
			if err := checkStorageReplay(ctx, tx, targetRevision, expectedRevision, "rollback", idempotencyKey); err != nil {
				return platformconfig.Version{}, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return platformconfig.Version{}, err
		}
		return m.publicVersion(version)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, err
	}
	var currentRevision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM platform_config_current WHERE namespace = $1), 0)`, namespace).Scan(&currentRevision); err != nil {
		return platformconfig.Version{}, err
	}
	if currentRevision != expectedRevision {
		return platformconfig.Version{}, fmt.Errorf("%w: expected %d current %d", platformconfig.ErrRevisionConflict, expectedRevision, currentRevision)
	}
	if namespace == "storage" {
		if err := m.authorizeSwitch(ctx, tx, targetRevision, expectedRevision); err != nil {
			return platformconfig.Version{}, err
		}
	}

	var targetPayload []byte
	var targetSchema int
	if err := tx.QueryRow(ctx, `
		SELECT payload, schema_version
		FROM platform_config_versions
		WHERE namespace = $1 AND revision = $2 AND state IN ('published', 'rolled_back')`, namespace, targetRevision).Scan(&targetPayload, &targetSchema); errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.Version{}, platformconfig.ErrVersionNotFound
	} else if err != nil {
		return platformconfig.Version{}, err
	}
	var revision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(revision), 0) + 1 FROM platform_config_versions WHERE namespace = $1`, namespace).Scan(&revision); err != nil {
		return platformconfig.Version{}, err
	}
	if namespace == "storage" {
		var fields map[string]any
		if err := json.Unmarshal(targetPayload, &fields); err != nil {
			return platformconfig.Version{}, err
		}
		cfg, _, err := m.storage.candidate(fields, targetRevision)
		if err != nil {
			return platformconfig.Version{}, err
		}
		fields["access_key"], fields["secret_key"] = cfg.AccessKeyID, cfg.SecretAccessKey
		sealed, err := m.storage.protect(fields, revision)
		if err != nil {
			return platformconfig.Version{}, err
		}
		targetPayload, err = json.Marshal(sealed)
		if err != nil {
			return platformconfig.Version{}, err
		}
	}
	version, err = scanPostgresVersion(tx.QueryRow(ctx, `
		INSERT INTO platform_config_versions
			(namespace, revision, schema_version, state, payload, actor_id, reason, idempotency_key, published_at)
		VALUES ($1, $2, $3, 'published', $4::jsonb, NULLIF($5, '')::uuid, $6, $7, now())
		RETURNING namespace, revision, schema_version, state, payload,
		          COALESCE(actor_id::text, ''), reason, idempotency_key,
		          created_at, published_at`, namespace, revision, targetSchema, targetPayload, actorID, reason, idempotencyKey))
	if err != nil {
		return platformconfig.Version{}, err
	}
	if platformconfig.AIProvider(namespace) != "" {
		key, err := m.aiSecret(ctx, tx, namespace, targetRevision)
		if err != nil {
			return platformconfig.Version{}, err
		}
		sealed := m.encryptAI(namespace, revision, key)
		if _, err = tx.Exec(ctx, "UPDATE platform_config_versions SET ai_key_ciphertext=$3 WHERE namespace=$1 AND revision=$2", namespace, revision, sealed); err != nil {
			return platformconfig.Version{}, err
		}
	}
	if err := setCurrentAndAudit(ctx, tx, version, actorID, "rollback", reason, idempotencyKey); err != nil {
		return platformconfig.Version{}, err
	}
	if platformconfig.AIProvider(namespace) != "" {
		_, err := tx.Exec(ctx, `UPDATE platform_config_audit_events SET metadata=jsonb_build_object('target',$4::bigint,'expected',$5::bigint) WHERE namespace=$1 AND action=$2 AND idempotency_key=$3`, namespace, "rollback", idempotencyKey, targetRevision, expectedRevision)
		if err != nil {
			return platformconfig.Version{}, err
		}
	}
	if namespace == "storage" {
		if err := recordStorageSwitch(ctx, tx, version.Revision, targetRevision, expectedRevision, "rollback", idempotencyKey); err != nil {
			return platformconfig.Version{}, err
		}
	}
	if err := notifyRevision(ctx, tx, namespace, version.Revision); err != nil {
		return platformconfig.Version{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return platformconfig.Version{}, err
	}
	return m.publicVersion(version)
}

func (m *PostgresManager) Test(ctx context.Context, namespace string, payload map[string]any) error {
	if platformconfig.AIProvider(namespace) != "" {
		return ErrAIUnverified
	}
	if namespace == "storage" {
		return platformconfig.ErrStorageNotReady
	}
	return m.validatePayload(namespace, payload)
}

func (m *PostgresManager) begin(ctx context.Context) (pgx.Tx, error) {
	if err := m.requireDatabase(); err != nil {
		return nil, err
	}
	return m.db.Begin(ctx)
}

func (m *PostgresManager) requireDatabase() error {
	if m == nil || m.db == nil {
		return errors.New("platform configuration database is required")
	}
	return nil
}

func (m *PostgresManager) validateNamespace(namespace string) error {
	if m == nil || m.registry == nil {
		return platformconfig.ErrUnknownNamespace
	}
	_, err := m.registry.SchemaVersion(namespace)
	return err
}

func (m *PostgresManager) validatePayload(namespace string, payload map[string]any) error {
	if err := m.validateNamespace(namespace); err != nil {
		return err
	}
	return m.registry.Validate(namespace, payload)
}

func (m *PostgresManager) registryVersion(namespace string) int {
	version, _ := m.registry.SchemaVersion(namespace)
	return version
}

func (m *PostgresManager) publicVersion(version platformconfig.Version) (platformconfig.Version, error) {
	redacted, err := m.registry.Redact(version.Namespace, version.Payload)
	if err != nil {
		return platformconfig.Version{}, err
	}
	version.Payload = redacted
	return version, nil
}

type postgresVersionScanner interface {
	Scan(...any) error
}

func scanPostgresVersion(scanner postgresVersionScanner) (platformconfig.Version, error) {
	var version platformconfig.Version
	var rawPayload []byte
	var publishedAt pgtype.Timestamptz
	if err := scanner.Scan(&version.Namespace, &version.Revision, &version.SchemaVersion, &version.State, &rawPayload, &version.ActorID, &version.Reason, &version.IdempotencyKey, &version.CreatedAt, &publishedAt); err != nil {
		return platformconfig.Version{}, err
	}
	if err := json.Unmarshal(rawPayload, &version.Payload); err != nil {
		return platformconfig.Version{}, err
	}
	if publishedAt.Valid {
		published := publishedAt.Time.UTC()
		version.PublishedAt = &published
	}
	return version, nil
}

func lockNamespace(ctx context.Context, tx pgx.Tx, namespace string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, namespace)
	return err
}

func setCurrentAndAudit(ctx context.Context, tx pgx.Tx, version platformconfig.Version, actorID, action, reason, idempotencyKey string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO platform_config_current (namespace, revision, version_id, updated_at)
		VALUES ($1, $2, (SELECT id FROM platform_config_versions WHERE namespace = $1 AND revision = $2), now())
		ON CONFLICT (namespace) DO UPDATE SET revision = EXCLUDED.revision, version_id = EXCLUDED.version_id, updated_at = EXCLUDED.updated_at`, version.Namespace, version.Revision); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO platform_config_audit_events (namespace, revision, actor_id, action, reason, result, metadata, idempotency_key)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, 'published', '{}'::jsonb, $6)
		ON CONFLICT (namespace, action, idempotency_key) DO NOTHING`, version.Namespace, version.Revision, actorID, action, reason, idempotencyKey)
	return err
}

func notifyRevision(ctx context.Context, tx pgx.Tx, namespace string, revision int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_notify('platform_config_revision', json_build_object('namespace', $1::text, 'revision', $2::bigint)::text)`, namespace, revision)
	return err
}
