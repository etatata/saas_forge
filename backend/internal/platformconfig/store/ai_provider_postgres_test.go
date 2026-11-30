package platformstore

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/platformconfig"
)

func TestAIProviderCredentialsInIsolatedDatabase(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"OPENROUTER_API_KEY", "REPLICATE_API_KEY", "FALAI_API_KEY"} {
		t.Setenv(name, "")
	}
	pool := storageTestPool(t)
	manager := NewPostgresManager(pool, platformconfig.NewRegistry())
	require.NoError(t, manager.ConfigureAI(bytes.Repeat([]byte{41}, 32)))
	for _, namespace := range []string{"ai-openrouter", "ai-replicate", "ai-falai"} {
		t.Run(namespace, func(t *testing.T) {
			_, err := manager.SaveDraft(ctx, namespace, map[string]any{}, "", "missing key", "missing")
			require.Error(t, err)
			secret := "synthetic-only-" + namespace
			draft, err := manager.SaveDraft(ctx, namespace, map[string]any{"api_key": secret}, "", "first draft", "first")
			require.NoError(t, err)
			require.EqualValues(t, 1, draft.Revision)
			encoded, err := json.Marshal(draft.Payload)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), secret)
			history, err := manager.History(ctx, namespace)
			require.NoError(t, err)
			require.Len(t, history, 1)
			require.Equal(t, draft.Payload, history[0].Payload)
			var persisted string
			require.NoError(t, pool.QueryRow(ctx, "SELECT payload::text FROM platform_config_versions WHERE namespace=$1 AND revision=$2", namespace, draft.Revision).Scan(&persisted))
			require.NotContains(t, persisted, secret)
			_, err = manager.Publish(ctx, namespace, draft.Revision, 0, "", "untested", "early")
			require.Error(t, err)
			_, exists, err := manager.Current(ctx, namespace)
			require.NoError(t, err)
			require.False(t, exists)
		})
	}
}

func TestAIProviderRestartRotationAndRollback(t *testing.T) {
	ctx := context.Background()
	pool := storageTestPool(t)
	const ns = "ai-openrouter"
	expected := "first-environment-test-only"
	t.Setenv("OPENROUTER_API_KEY", expected)
	var rejected bool
	connection := func() *PostgresManager {
		m := NewPostgresManager(pool, platformconfig.NewRegistry())
		require.NoError(t, m.ConfigureAI(bytes.Repeat([]byte{42}, 32)))
		m.SetAIProbe(func(_ context.Context, scope, secret string) error {
			require.Equal(t, ns, scope)
			require.Equal(t, expected, secret)
			if rejected {
				return ErrAIUnverified
			}
			return nil
		})
		return m
	}
	manager := connection()
	publish := func(payload map[string]any, previous int64, id string) platformconfig.Version {
		draft, err := manager.SaveDraft(ctx, ns, payload, "", "fixture", id+"-draft")
		require.NoError(t, err)
		require.NoError(t, manager.ProbeAI(ctx, ns, draft.Revision))
		active, err := manager.Publish(ctx, ns, draft.Revision, previous, "", "fixture", id+"-publish")
		require.NoError(t, err)
		return active
	}
	first := publish(map[string]any{}, 0, "initial")
	t.Setenv("OPENROUTER_API_KEY", "changed-environment-test-only")
	manager = connection()
	kept := publish(map[string]any{}, first.Revision, "retain")
	expected = "explicit-replacement-test-only"
	rotated := publish(map[string]any{"api_key": expected}, kept.Revision, "rotate")
	expected = "first-environment-test-only"
	rejected = true
	_, err := manager.Rollback(ctx, ns, first.Revision, rotated.Revision, "", "reject", "revoked")
	require.Error(t, err)
	active, ok, err := manager.Current(ctx, ns)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, rotated.Revision, active.Revision)
	rejected = false
	back, err := manager.Rollback(ctx, ns, first.Revision, rotated.Revision, "", "restore", "restore")
	require.NoError(t, err)
	require.Greater(t, back.Revision, rotated.Revision)
	manager = connection()
	require.NoError(t, manager.ProbeAI(ctx, ns, back.Revision))
}
