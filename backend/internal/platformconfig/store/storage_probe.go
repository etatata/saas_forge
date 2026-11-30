package platformstore

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"saasforge.local/backend/internal/platformconfig"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
)

type StorageFactory func(port.ProjectConfig) (port.ProjectStore, error)

type storageAccess struct {
	makeStore StorageFactory
	aead      cipher.AEAD
	key       []byte
}

func (m *PostgresManager) ConfigureStorage(factory StorageFactory, key []byte) error {
	if len(key) != 32 || factory == nil {
		return platformconfig.ErrStorageNotReady
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCMWithRandomNonce(b)
	if err != nil {
		return err
	}
	m.storage = storageAccess{makeStore: factory, aead: aead, key: bytes.Clone(key)}
	return nil
}

// platformconfig.Version-bound ciphertext keeps the stored fields private even if a database
// reader can see configuration history. Public API views use platformconfig.Registry.Redact.
func (s storageAccess) protect(payload map[string]any, revision int64) (map[string]any, error) {
	if s.aead == nil {
		return nil, platformconfig.ErrStorageNotReady
	}
	res := make(map[string]any, len(payload))
	for k, v := range payload {
		res[k] = v
	}
	for _, k := range []string{"access_key", "secret_key"} {
		value, _ := res[k].(string)
		if value == "" || value == platformconfig.RedactedSecret {
			return nil, platformconfig.ErrStorageNotReady
		}
		aad, _ := json.Marshal([]any{"storage", revision, k})
		res[k] = "sealed:v1:" + base64.RawStdEncoding.EncodeToString(s.aead.Seal(nil, nil, []byte(value), aad))
	}
	return res, nil
}

func storageTarget(payload map[string]any) port.ProjectConfig {
	field := func(k string) string { value, _ := payload[k].(string); return value }
	pathStyle, _ := payload["path_style"].(bool)
	return port.ProjectConfig{
		Provider: field("provider"), Bucket: field("bucket"), Region: field("region"),
		Endpoint: field("endpoint"), Prefix: field("prefix"), PathStyle: pathStyle,
	}
}

// Only the currently active target may supply omitted write-only fields.
// The namespace lock held by SaveDraft keeps that choice stable until commit.
func (m *PostgresManager) protectStorageDraft(ctx context.Context, tx pgx.Tx, payload map[string]any, revision int64) (map[string]any, error) {
	keep := func(key string) bool {
		value, _ := payload[key].(string)
		return value == "" || value == platformconfig.RedactedSecret
	}
	keepID, keepSecret := keep("access_key"), keep("secret_key")
	if keepID || keepSecret {
		var activeRevision int64
		err := tx.QueryRow(ctx, "SELECT revision FROM platform_config_current WHERE namespace='storage'").Scan(&activeRevision)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, platformconfig.ErrStorageNotReady
		}
		if err != nil {
			return nil, err
		}
		active, _, err := m.storageConfig(ctx, tx, activeRevision)
		if err != nil {
			return nil, err
		}
		id, secret := active.AccessKeyID, active.SecretAccessKey
		active.AccessKeyID, active.SecretAccessKey = "", ""
		if active != storageTarget(payload) {
			return nil, platformconfig.ErrStorageNotReady
		}
		payload = maps.Clone(payload)
		if keepID {
			payload["access_key"] = id
		}
		if keepSecret {
			payload["secret_key"] = secret
		}
	}
	return m.storage.protect(payload, revision)
}

func (s storageAccess) candidate(payload map[string]any, revision int64) (port.ProjectConfig, string, error) {
	cfg := storageTarget(payload)
	if s.aead == nil || s.makeStore == nil {
		return cfg, "", platformconfig.ErrStorageNotReady
	}
	field := func(k string) string { v, _ := payload[k].(string); return v }
	for _, f := range []struct {
		k    string
		dest *string
	}{{"access_key", &cfg.AccessKeyID}, {"secret_key", &cfg.SecretAccessKey}} {
		value := field(f.k)
		if strings.HasPrefix(value, "sealed:v1:") {
			b, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, "sealed:v1:"))
			if err != nil {
				return cfg, "", platformconfig.ErrStorageNotReady
			}
			aad, _ := json.Marshal([]any{"storage", revision, f.k})
			clear, err := s.aead.Open(nil, nil, b, aad)
			if err != nil {
				return cfg, "", platformconfig.ErrStorageNotReady
			}
			value = string(clear)
		}
		if value == "" || value == platformconfig.RedactedSecret {
			return cfg, "", platformconfig.ErrStorageNotReady
		}
		*f.dest = value
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, "", err
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write(raw)
	return cfg, hex.EncodeToString(mac.Sum(nil)), nil
}

func probeStorageObject(ctx context.Context, s port.ProjectStore) (status string) {
	key := "_saasforge/probes/" + rand.Text()
	buf := make([]byte, 64)
	if _, err := rand.Read(buf); err != nil {
		return "failed"
	}
	if err := s.Create(ctx, key, bytes.NewReader(buf), int64(len(buf)), "application/octet-stream"); err != nil {
		return "failed"
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if s.Delete(cleanup, key) != nil {
			status = "cleanup_failed"
			return
		}
		body, err := s.Open(cleanup, key)
		if body != nil {
			body.Close()
		}
		if !errors.Is(err, port.ErrMissing) {
			status = "cleanup_failed"
		}
	}()
	if !errors.Is(s.Create(ctx, key, bytes.NewReader([]byte("x")), 1, "application/octet-stream"), port.ErrExists) {
		return "failed"
	}
	body, err := s.Open(ctx, key)
	if err != nil {
		return "failed"
	}
	read, err := io.ReadAll(io.LimitReader(body, int64(len(buf)+1)))
	closeErr := body.Close()
	if err != nil || closeErr != nil || !bytes.Equal(read, buf) || !errors.Is(s.AnonymousRead(ctx, key), port.ErrDenied) {
		return "failed"
	}
	return "passed"
}

type storageRow interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (m *PostgresManager) storageConfig(ctx context.Context, q storageRow, revision int64) (port.ProjectConfig, string, error) {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT payload FROM platform_config_versions WHERE namespace='storage' AND revision=$1`, revision).Scan(&raw); err != nil {
		return port.ProjectConfig{}, "", err
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return port.ProjectConfig{}, "", err
	}
	return m.storage.candidate(fields, revision)
}

func (m *PostgresManager) ProbeStorage(ctx context.Context, revision, expected int64, actor, reason, key string) (platformconfig.StorageProbe, error) {
	if revision < 1 || key == "" || strings.TrimSpace(reason) == "" {
		return platformconfig.StorageProbe{}, platformconfig.ErrIdempotency
	}
	cfg, stamp, err := m.storageConfig(ctx, m.db, revision)
	if err != nil {
		return platformconfig.StorageProbe{}, err
	}
	target, err := m.storage.makeStore(cfg)
	if err != nil {
		return platformconfig.StorageProbe{}, platformconfig.ErrStorageNotReady
	}
	deadline, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	status := probeStorageObject(deadline, target)
	tx, err := m.begin(ctx)
	if err != nil {
		return platformconfig.StorageProbe{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockNamespace(ctx, tx, "storage"); err != nil {
		return platformconfig.StorageProbe{}, err
	}
	var current int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM platform_config_current WHERE namespace='storage'),0)`).Scan(&current); err != nil {
		return platformconfig.StorageProbe{}, err
	}
	if expected != current {
		return platformconfig.StorageProbe{}, platformconfig.ErrRevisionConflict
	}
	_, again, err := m.storageConfig(ctx, tx, revision)
	if err != nil || again != stamp {
		return platformconfig.StorageProbe{}, platformconfig.ErrStorageNotReady
	}
	probe := platformconfig.StorageProbe{Revision: revision, Status: status}
	dbStatus := "failed"
	if status == "passed" {
		dbStatus = status
	}
	err = tx.QueryRow(ctx, `INSERT INTO platform_config_probes(namespace,revision,status,summary,error_code)
	VALUES('storage',$1,$2,jsonb_build_object('credentialStamp',$3::text),$4)
	ON CONFLICT(namespace,revision) DO UPDATE SET status=EXCLUDED.status,summary=EXCLUDED.summary,
	error_code=EXCLUDED.error_code,created_at=clock_timestamp()
	RETURNING created_at + interval '1 hour'`, revision, dbStatus, stamp, status).Scan(&probe.ExpiresAt)
	if err != nil {
		return platformconfig.StorageProbe{}, err
	}
	if err = storageAudit(ctx, tx, revision, actor, "probe", reason, status, key); err != nil {
		return platformconfig.StorageProbe{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return platformconfig.StorageProbe{}, err
	}
	if status != "passed" {
		return probe, platformconfig.ErrStorageProbe
	}
	return probe, nil
}

func storageAudit(ctx context.Context, tx pgx.Tx, revision int64, actor, action, reason, result, key string) error {
	_, err := tx.Exec(ctx, `INSERT INTO platform_config_audit_events(namespace,revision,actor_id,action,reason,result,idempotency_key)
	VALUES('storage',$1,NULLIF($2,'')::uuid,$3,$4,$5,$6) ON CONFLICT(namespace,action,idempotency_key) DO NOTHING`, revision, actor, action, reason, result, key)
	return err
}
func (m *PostgresManager) requireStorageProbe(ctx context.Context, tx pgx.Tx, revision int64) error {
	_, stamp, err := m.storageConfig(ctx, tx, revision)
	if err != nil {
		return err
	}
	var ok bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_config_probes WHERE namespace='storage' AND revision=$1 AND status='passed' AND summary->>'credentialStamp'=$2 AND created_at+interval '1 hour'>clock_timestamp())`, revision, stamp).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return platformconfig.ErrStorageNotReady
	}
	return nil
}
