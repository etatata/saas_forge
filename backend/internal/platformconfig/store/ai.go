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
	if platformconfig.AIProvider(ns) == "" || rev < 1 {
		return ErrAIUnverified
	}
	key, err := m.aiSecret(ctx, m.db, ns, rev)
	if err != nil {
		return err
	}
	status := "failed"
	if m.aiProbe != nil && m.aiProbe(ctx, ns, key) == nil {
		status = "passed"
	}
	var recorded string
	err = m.db.QueryRow(ctx, `INSERT INTO platform_config_probes(namespace,revision,status) VALUES($1,$2,$3)
 ON CONFLICT(namespace,revision) DO UPDATE SET status=excluded.status,created_at=now() RETURNING status`, ns, rev, status).Scan(&recorded)
	if err != nil {
		return err
	}
	if recorded != "passed" {
		return ErrAIUnverified
	}
	return nil
}
