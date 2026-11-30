package platformstore

import (
	"bytes"
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/platformconfig"
)

func TestStorageDraftCanRetainCredentialsOnlyForCurrentTarget(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	m := NewPostgresManager(pool, nil)
	m.SetStorageInventory(func(context.Context, pgx.Tx) (bool, error) { return false, nil })
	var seen port.ProjectConfig
	require.NoError(t, m.ConfigureStorage(func(cfg port.ProjectConfig) (port.ProjectStore, error) {
		seen = cfg
		return &probeTarget{objects: map[string][]byte{}}, nil
	}, bytes.Repeat([]byte{19}, 32)))
	payload := testStorageCandidate("private-bucket")
	initialID, initialSecret := payload["access_key"], payload["secret_key"]
	draft, err := m.SaveDraft(ctx, "storage", payload, "", "initialize", "init")
	require.NoError(t, err)
	delete(payload, "access_key")
	payload["secret_key"] = platformconfig.RedactedSecret
	_, err = m.SaveDraft(ctx, "storage", payload, "", "unpublished target", "no-current")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	_, err = m.ProbeStorage(ctx, draft.Revision, 0, "", "check", "init-probe")
	require.NoError(t, err)
	_, err = m.Publish(ctx, "storage", draft.Revision, 0, "", "activate", "activate")
	require.NoError(t, err)
	kept, err := m.SaveDraft(ctx, "storage", payload, "", "retain existing fields", "keep")
	require.NoError(t, err)
	require.Equal(t, platformconfig.RedactedSecret, kept.Payload["secret_key"])
	require.Equal(t, platformconfig.RedactedSecret, kept.Payload["access_key"])
	require.ErrorIs(t, m.ChangeStorageMaintenance(ctx, "open", kept.Revision, draft.Revision, "", "new draft needs its own probe", "premature"), platformconfig.ErrStorageNotReady)
	_, err = m.ProbeStorage(ctx, kept.Revision, draft.Revision, "", "new binding", "reprobe")
	require.NoError(t, err)
	require.True(t, initialID == seen.AccessKeyID && initialSecret == seen.SecretAccessKey, "the probe must use the current target's credentials")
	payload["secret_key"] = "rotated-fixture"
	rotated, err := m.SaveDraft(ctx, "storage", payload, "", "rotate one field", "rotate")
	require.NoError(t, err)
	_, err = m.ProbeStorage(ctx, rotated.Revision, draft.Revision, "", "probe rotated candidate", "rotation-probe")
	require.NoError(t, err)
	require.True(t, seen.AccessKeyID == initialID && seen.SecretAccessKey == "rotated-fixture")
	var cleartext bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM platform_config_audit_events e WHERE to_jsonb(e)::text LIKE '%' || $1::text || '%' OR to_jsonb(e)::text LIKE '%' || $2::text || '%')", initialSecret, seen.SecretAccessKey).Scan(&cleartext))
	require.False(t, cleartext)
	payload["bucket"] = "another-bucket"
	_, err = m.SaveDraft(ctx, "storage", payload, "", "different bucket", "different-bucket")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	payload["bucket"] = "private-bucket"
	payload["provider"], payload["region"], payload["endpoint"] = "r2", "auto", "https://matrix.r2.cloudflarestorage.com"
	_, err = m.SaveDraft(ctx, "storage", payload, "", "different provider", "different-provider")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
}
