package platformconfig

import (
	"bytes"
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/testutil"
)

func storageTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testutil.MigratedDatabase(t)
	var schema string
	require.NoError(t, db.QueryRow("SELECT current_schema()").Scan(&schema))
	cfg, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
func testStorageCandidate(bucket string) map[string]any {
	return map[string]any{"provider": "s3", "bucket": bucket, "region": "us-east-1", "endpoint": "https://s3.us-east-1.amazonaws.com", "access_key": "local-test", "secret_key": "unit-test-value"}
}
func TestStorageProbeBindsCredentialAndExpiry(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	manager := NewPostgresManager(pool, NewRegistry())
	mock := &probeTarget{objects: map[string][]byte{}}
	require.NoError(t, manager.ConfigureStorage(func(cfg port.ProjectConfig) (port.ProjectStore, error) {
		require.Equal(t, "unit-test-value", cfg.SecretAccessKey)
		return mock, nil
	}, bytes.Repeat([]byte{11}, 32)))
	draft, err := manager.SaveDraft(ctx, "storage", testStorageCandidate("bucket-one"), "", "initial", "draft")
	require.NoError(t, err)
	require.Equal(t, RedactedSecret, draft.Payload["secret_key"])
	var raw string
	require.NoError(t, pool.QueryRow(ctx, "SELECT payload::text FROM platform_config_versions WHERE namespace='storage' AND revision=$1", draft.Revision).Scan(&raw))
	require.NotContains(t, raw, "unit-test-value")
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "before probe", "early")
	require.ErrorIs(t, err, ErrStorageNotReady)
	probe, err := manager.ProbeStorage(ctx, draft.Revision, 0, "", "verify", "probe-one")
	require.NoError(t, err)
	require.Equal(t, "passed", probe.Status)
	_, err = pool.Exec(ctx, "UPDATE platform_config_probes SET created_at=now()-interval '2 hours' WHERE revision=$1", draft.Revision)
	require.NoError(t, err)
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "expired", "expired")
	require.ErrorIs(t, err, ErrStorageNotReady)
	_, err = manager.ProbeStorage(ctx, draft.Revision, 0, "", "refresh", "probe-two")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "UPDATE platform_config_versions SET payload=jsonb_set(payload,'{secret_key}',to_jsonb('rotated-local-value'::text)) WHERE namespace='storage' AND revision=$1", draft.Revision)
	require.NoError(t, err)
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "changed credentials", "rotated")
	require.ErrorIs(t, err, ErrStorageNotReady)
}
