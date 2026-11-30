package platformstore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/platformconfig"
)

var ErrAIUnverified = errors.New("AI provider credentials are unverified")
var errAIKey = errors.New("AI provider credential unavailable")

func (m *PostgresManager) ConfigureAI(key []byte) error {
	if len(key) != 32 {
		return errAIKey
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	m.aiCipher, err = cipher.NewGCMWithRandomNonce(b)
	return err
}

func (m *PostgresManager) SetAIProbe(probe func(context.Context, string, string) error) {
	m.aiProbe = probe
}
func aiEnv(ns string) string {
	return map[string]string{"ai-openrouter": "OPENROUTER_API_KEY", "ai-replicate": "REPLICATE_API_KEY", "ai-falai": "FALAI_API_KEY"}[ns]
}
func (m *PostgresManager) encryptAI(ns string, rev int64, key string) []byte {
	return m.aiCipher.Seal(nil, nil, []byte(key), []byte(fmt.Sprintf("%s/%d", ns, rev)))
}

type aiReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (m *PostgresManager) aiSecret(ctx context.Context, q aiReader, ns string, rev int64) (string, error) {
	if m.aiCipher == nil {
		return "", errAIKey
	}
	var sealed []byte
	if err := q.QueryRow(ctx, "SELECT ai_key_ciphertext FROM platform_config_versions WHERE namespace=$1 AND revision=$2", ns, rev).Scan(&sealed); err != nil {
		return "", err
	}
	key, err := m.aiCipher.Open(nil, nil, sealed, []byte(fmt.Sprintf("%s/%d", ns, rev)))
	if err != nil {
		return "", errAIKey
	}
	return string(key), nil
}
func (m *PostgresManager) sealAIDraft(ctx context.Context, tx pgx.Tx, ns string, rev int64, payload map[string]any) ([]byte, error) {
	if m.aiCipher == nil {
		return nil, errAIKey
	}
	key, _ := payload["api_key"].(string)
	if strings.TrimSpace(key) == "" || key == platformconfig.RedactedSecret {
		var current int64
		err := tx.QueryRow(ctx, "SELECT revision FROM platform_config_current WHERE namespace=$1", ns).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			key = os.Getenv(aiEnv(ns))
		} else if err == nil {
			key, err = m.aiSecret(ctx, tx, ns, current)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	if strings.TrimSpace(key) == "" {
		return nil, errAIKey
	}
	return m.encryptAI(ns, rev, key), nil
}
func (m *PostgresManager) ProbeAI(ctx context.Context, ns string, rev int64) error {
	return m.probeAI(ctx, m.db, ns, rev)
}
func (m *PostgresManager) probeAI(ctx context.Context, q aiReader, ns string, rev int64) error {
	if platformconfig.AIProvider(ns) == "" || rev < 1 {
		return ErrAIUnverified
	}
	key, err := m.aiSecret(ctx, q, ns, rev)
	if err != nil {
		return err
	}
	status := "failed"
	if m.aiProbe != nil && m.aiProbe(ctx, ns, key) == nil {
		status = "passed"
	}
	var recorded string
	err = q.QueryRow(ctx, `INSERT INTO platform_config_probes(namespace,revision,status) VALUES($1,$2,$3)
 ON CONFLICT(namespace,revision) DO UPDATE SET status=excluded.status,created_at=now() RETURNING status`, ns, rev, status).Scan(&recorded)
	if err != nil {
		return err
	}
	if recorded != "passed" {
		return ErrAIUnverified
	}
	return nil
}

func (m *PostgresManager) AIProviders(ctx context.Context) ([]platformconfig.AIProviderSummary, error) {
	items := make([]platformconfig.AIProviderSummary, 0, 3)
	for _, ns := range []string{"ai-openrouter", "ai-replicate", "ai-falai"} {
		item := platformconfig.AIProviderSummary{Namespace: ns, Provider: platformconfig.AIProvider(ns), Source: "unconfigured", ProbeStatus: "untested"}
		err := m.db.QueryRow(ctx, `SELECT c.revision,COALESCE(p.status,'untested') FROM platform_config_current c LEFT JOIN platform_config_probes p ON p.namespace=c.namespace AND p.revision=c.revision WHERE c.namespace=$1`, ns).Scan(&item.Revision, &item.ProbeStatus)
		switch {
		case err == nil:
			item.Source = "database"
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		case os.Getenv(aiEnv(ns)) != "":
			item.Source = "environment"
		}
		items = append(items, item)
	}
	return items, nil
}

// ProbeAIRequest binds the admin request to one credential revision and stores a safe receipt.
func (m *PostgresManager) ProbeAIRequest(ctx context.Context, ns string, rev int64, actor, id string) error {
	// The claim expires after the bounded probe timeout if its process stops.
	var claimed bool
	err := m.db.QueryRow(ctx, `WITH claim AS (
 INSERT INTO platform_config_audit_events(namespace,revision,actor_id,action,result,idempotency_key)
 VALUES($1,$2,NULLIF($3,'')::uuid,'test','pending',$4)
 ON CONFLICT(namespace,action,idempotency_key) DO UPDATE SET created_at=now()
 WHERE platform_config_audit_events.result='pending' AND platform_config_audit_events.revision=excluded.revision
 AND platform_config_audit_events.created_at < now()-interval '2 minutes'
 RETURNING 1) SELECT EXISTS(SELECT FROM claim)`, ns, rev, actor, id).Scan(&claimed)
	if err != nil {
		return err
	}
	if !claimed {
		var prior int64
		var result string
		err = m.db.QueryRow(ctx, `SELECT revision,result FROM platform_config_audit_events WHERE namespace=$1 AND action='test' AND idempotency_key=$2`, ns, id).Scan(&prior, &result)
		if err != nil {
			return err
		}
		if prior != rev {
			return platformconfig.ErrIdempotency
		}
		if result != "passed" {
			return ErrAIUnverified
		}
		return nil
	}
	key, err := m.aiSecret(ctx, m.db, ns, rev)
	result := "failed"
	if err == nil && m.aiProbe != nil && m.aiProbe(ctx, ns, key) == nil {
		result = "passed"
	}
	tx, err := m.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO platform_config_probes(namespace,revision,status) VALUES($1,$2,$3) ON CONFLICT(namespace,revision) DO UPDATE SET status=excluded.status,created_at=now()`, ns, rev, result); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE platform_config_audit_events SET result=$3 WHERE namespace=$1 AND action='test' AND idempotency_key=$2`, ns, id, result); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if result != "passed" {
		return ErrAIUnverified
	}
	return nil
}
func aiReplay(ctx context.Context, q aiReader, ns, action, id string, target, expected int64) (bool, error) {
	var matches bool
	err := q.QueryRow(ctx, `SELECT metadata=jsonb_build_object('target',$4::bigint,'expected',$5::bigint) FROM platform_config_audit_events WHERE namespace=$1 AND action=$2 AND idempotency_key=$3`, ns, action, id, target, expected).Scan(&matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !matches {
		return false, platformconfig.ErrIdempotency
	}
	return true, nil
}

// ResolveAIProvider builds a provider adapter from the requested published
// revision. A historical revision is never replaced by the current key.
func (m *PostgresManager) ResolveAIProvider(ctx context.Context, key, model string, requestedRevision int64) (provider.Adapter, int64, error) {
	ns := platformconfig.AINamespace(key)
	if ns == "" {
		return nil, 0, errAIKey
	}
	revision := requestedRevision
	if revision < 1 {
		var current int64
		err := m.db.QueryRow(ctx, "SELECT revision FROM platform_config_current WHERE namespace=$1", ns).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			revision = 0
		} else if err != nil {
			return nil, 0, err
		} else {
			revision = current
		}
	}
	keyValue := ""
	if revision > 0 {
		value, err := m.aiSecret(ctx, m.db, ns, revision)
		if err != nil {
			return nil, 0, err
		}
		keyValue = value
	} else {
		keyValue = os.Getenv(aiEnv(ns))
	}
	adapter, err := provider.NewNative(key, model, keyValue, nil)
	if err != nil {
		return nil, 0, err
	}
	return adapter, revision, nil
}
