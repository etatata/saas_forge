package platformstore

import (
	"bytes"
	"context"
	"errors"
	"saasforge.local/backend/internal/platformconfig"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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
	manager := NewPostgresManager(pool, platformconfig.NewRegistry())
	mock := &probeTarget{objects: map[string][]byte{}}
	require.NoError(t, manager.ConfigureStorage(func(cfg port.ProjectConfig) (port.ProjectStore, error) {
		require.Equal(t, "unit-test-value", cfg.SecretAccessKey)
		return mock, nil
	}, bytes.Repeat([]byte{11}, 32)))
	draft, err := manager.SaveDraft(ctx, "storage", testStorageCandidate("bucket-one"), "", "initial", "draft")
	require.NoError(t, err)
	require.Equal(t, platformconfig.RedactedSecret, draft.Payload["secret_key"])
	var raw string
	require.NoError(t, pool.QueryRow(ctx, "SELECT payload::text FROM platform_config_versions WHERE namespace='storage' AND revision=$1", draft.Revision).Scan(&raw))
	require.NotContains(t, raw, "unit-test-value")
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "before probe", "early")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	probe, err := manager.ProbeStorage(ctx, draft.Revision, 0, "", "verify", "probe-one")
	require.NoError(t, err)
	require.Equal(t, "passed", probe.Status)
	_, err = pool.Exec(ctx, "UPDATE platform_config_probes SET created_at=now()-interval '2 hours' WHERE revision=$1", draft.Revision)
	require.NoError(t, err)
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "expired", "expired")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	_, err = manager.ProbeStorage(ctx, draft.Revision, 0, "", "refresh", "probe-two")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "UPDATE platform_config_versions SET payload=jsonb_set(payload,'{secret_key}',to_jsonb('rotated-local-value'::text)) WHERE namespace='storage' AND revision=$1", draft.Revision)
	require.NoError(t, err)
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "changed credentials", "rotated")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
}

func TestStorageMaintenanceDrainsAdmissionsAcrossInstances(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	newManager := func() *PostgresManager {
		m := NewPostgresManager(pool, platformconfig.NewRegistry())
		m.SetStorageInventory(func(context.Context, pgx.Tx) (bool, error) { return false, nil })
		require.NoError(t, m.ConfigureStorage(func(port.ProjectConfig) (port.ProjectStore, error) {
			return &probeTarget{objects: map[string][]byte{}}, nil
		}, bytes.Repeat([]byte{12}, 32)))
		return m
	}
	m := newManager()
	other := newManager()
	create := func(bucket string, expected int64) platformconfig.Version {
		v, err := m.SaveDraft(ctx, "storage", testStorageCandidate(bucket), "", "fixture", bucket)
		require.NoError(t, err)
		_, err = m.ProbeStorage(ctx, v.Revision, expected, "", "verify", "probe-"+bucket)
		require.NoError(t, err)
		return v
	}
	first := create("first-bucket", 0)
	_, err := m.Publish(ctx, "storage", first.Revision, 0, "", "first", "first")
	require.NoError(t, err)
	second := create("second-bucket", first.Revision)
	upload, err := other.BeginProjectOperation(ctx, first.Revision, "upload")
	require.NoError(t, err)
	sign, err := m.BeginProjectOperation(ctx, first.Revision, "sign")
	require.NoError(t, err)
	require.NoError(t, m.RegisterProjectSignature(ctx, sign.ID, time.Now().Add(time.Hour)))
	require.NoError(t, m.FinishProjectOperation(ctx, sign.ID))
	err = m.ChangeStorageMaintenance(ctx, "open", second.Revision, first.Revision, "", "drain", "open")
	require.NoError(t, err)
	state, err := other.StorageStatus(ctx, second.Revision)
	require.NoError(t, err)
	require.Equal(t, "draining", state.Phase)
	require.EqualValues(t, 1, state.PendingUploads)
	require.NotNil(t, state.LastSignedExpiry)
	_, err = other.BeginProjectOperation(ctx, first.Revision, "read")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	require.ErrorIs(t, m.RegisterProjectSignature(ctx, upload.ID, time.Now().Add(time.Hour)), platformconfig.ErrStorageNotReady)
	_, err = other.ResumeProjectUpload(ctx, upload.ID)
	require.NoError(t, err)
	require.NoError(t, other.FinishProjectOperation(ctx, upload.ID))
	err = other.ChangeStorageMaintenance(ctx, "confirm", second.Revision, first.Revision, "", "confirm", "confirm")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	require.NoError(t, m.ChangeStorageMaintenance(ctx, "cancel", second.Revision, first.Revision, "", "cancel", "cancel"))
	live, err := other.BeginProjectOperation(ctx, first.Revision, "read")
	require.NoError(t, err)
	require.NoError(t, other.FinishProjectOperation(ctx, live.ID))
}

func TestStoragePublishAndRollbackRequireConfirmedCopy(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	m := NewPostgresManager(pool, platformconfig.NewRegistry())
	m.SetStorageInventory(func(context.Context, pgx.Tx) (bool, error) { return false, nil })
	stores := map[string]*probeTarget{}
	require.NoError(t, m.ConfigureStorage(func(cfg port.ProjectConfig) (port.ProjectStore, error) {
		if stores[cfg.Bucket] == nil {
			stores[cfg.Bucket] = &probeTarget{objects: map[string][]byte{}}
		}
		return stores[cfg.Bucket], nil
	}, bytes.Repeat([]byte{14}, 32)))
	prepare := func(bucket string, expected int64) int64 {
		v, err := m.SaveDraft(ctx, "storage", testStorageCandidate(bucket), "", "stage", bucket)
		require.NoError(t, err)
		_, err = m.ProbeStorage(ctx, v.Revision, expected, "", "probe", "test-"+bucket)
		require.NoError(t, err)
		return v.Revision
	}
	first := prepare("first-bucket", 0)
	_, err := m.Publish(ctx, "storage", first, 0, "", "initial", "publish1")
	require.NoError(t, err)
	second := prepare("second-bucket", first)
	_, err = m.Publish(ctx, "storage", second, first, "", "too early", "early")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	switchTo := func(target, source int64, key string) {
		require.NoError(t, m.ChangeStorageMaintenance(ctx, "open", target, source, "", "stop", "open"+key))
		require.NoError(t, m.ChangeStorageMaintenance(ctx, "confirm", target, source, "", "manually copied changes and deletions", "confirm"+key))
	}
	switchTo(second, first, "2")
	published, err := m.Publish(ctx, "storage", second, first, "", "change", "publish2")
	require.NoError(t, err)
	replay, err := m.Publish(ctx, "storage", second, first, "", "change", "publish2")
	require.NoError(t, err)
	require.Equal(t, published.Revision, replay.Revision)
	_, err = m.Publish(ctx, "storage", first, first, "", "wrong replay", "publish2")
	require.ErrorIs(t, err, platformconfig.ErrRevisionConflict)
	_, err = m.BeginProjectOperation(ctx, first, "stale_cleanup")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	_, err = m.ProbeStorage(ctx, first, second, "", "reverse probe", "reverseProbe")
	require.NoError(t, err)
	_, err = m.Rollback(ctx, "storage", first, second, "", "too early", "earlyback")
	require.ErrorIs(t, err, platformconfig.ErrStorageNotReady)
	switchTo(first, second, "3")
	restored, err := m.Rollback(ctx, "storage", first, second, "", "reverse", "rollback")
	require.NoError(t, err)
	require.Greater(t, restored.Revision, second)
	read, err := m.BeginProjectOperation(ctx, restored.Revision, "read")
	require.NoError(t, err)
	require.Same(t, stores["first-bucket"], read.Store)
	require.NoError(t, m.FinishProjectOperation(ctx, read.ID))
	var changes int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM platform_config_audit_events WHERE namespace='storage' AND action IN ('publish','rollback')").Scan(&changes))
	require.Equal(t, 3, changes)
}

func TestStorageAdmissionRollsBackWithUploadSession(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	manager := NewPostgresManager(pool, platformconfig.NewRegistry())
	manager.SetStorageInventory(func(context.Context, pgx.Tx) (bool, error) { return false, nil })
	require.NoError(t, manager.ConfigureStorage(func(port.ProjectConfig) (port.ProjectStore, error) {
		return &probeTarget{objects: map[string][]byte{}}, nil
	}, bytes.Repeat([]byte{4}, 32)))
	draft, err := manager.SaveDraft(ctx, "storage", testStorageCandidate("valid-bucket"), "", "stage", "new")
	require.NoError(t, err)
	_, err = manager.ProbeStorage(ctx, draft.Revision, 0, "", "probe", "probe")
	require.NoError(t, err)
	_, err = manager.Publish(ctx, "storage", draft.Revision, 0, "", "publish", "publish")
	require.NoError(t, err)
	saveErr := errors.New("cannot save upload")
	err = manager.WithProjectUpload(ctx, func(tx pgx.Tx, op port.ProjectOperation) error {
		var inTx int
		require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM project_storage_operations WHERE id=$1", op.ID).Scan(&inTx))
		require.Equal(t, 1, inTx)
		return saveErr
	})
	require.ErrorIs(t, err, saveErr)
	state, err := manager.StorageStatus(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, state.PendingUploads)
}
