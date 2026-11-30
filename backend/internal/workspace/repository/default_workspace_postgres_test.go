package workspacestore_test

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity/infra"
	"saasforge.local/backend/internal/testutil"
	"saasforge.local/backend/internal/workspace"
	store "saasforge.local/backend/internal/workspace/repository"
	"testing"
)

func workspacePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema))
	cfg, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
func insertWorkspaceUser(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRow(context.Background(), "INSERT INTO users(email,email_verified_at) VALUES ($1,now()) RETURNING id::text", email).Scan(&id))
	return id
}
func savedDefault(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var saved string
	require.NoError(t, pool.QueryRow(context.Background(), "SELECT COALESCE(default_workspace_id::text,'') FROM users WHERE id=$1", id).Scan(&saved))
	return saved
}
func TestDefaultWorkspacePersistsAccessibleSelection(t *testing.T) {
	pool := workspacePool(t)
	s := store.NewCanonicalStore(pool, infra.WorkspacePreferences{})
	id := insertWorkspaceUser(t, pool, "owner@example.test")
	first, err := s.EnsureWorkspace(id)
	require.NoError(t, err)
	require.Equal(t, "owner", first.Role)
	require.Equal(t, first.ID, savedDefault(t, pool, id))
	other, err := s.CreateWorkspace(id, "Other", "new-space")
	require.NoError(t, err)
	result, err := s.SetDefaultWorkspace(id, other.WorkspaceID)
	require.NoError(t, err)
	require.Equal(t, other.WorkspaceID, result.ID)
	again, err := s.EnsureWorkspace(id)
	require.NoError(t, err)
	require.Equal(t, result.ID, again.ID)
	outsider := insertWorkspaceUser(t, pool, "outsider@example.test")
	foreign, err := s.EnsureWorkspace(outsider)
	require.NoError(t, err)
	_, err = s.SetDefaultWorkspace(id, foreign.ID)
	require.ErrorIs(t, err, workspace.ErrNotFound)
	require.Equal(t, result.ID, savedDefault(t, pool, id))
	_, err = pool.Exec(context.Background(), "UPDATE users SET default_workspace_id=gen_random_uuid() WHERE id=$1", id)
	require.NoError(t, err)
	fallback, err := s.EnsureWorkspace(id)
	require.NoError(t, err)
	require.Equal(t, first.ID, fallback.ID)
	require.Equal(t, fallback.ID, savedDefault(t, pool, id))
}
