package workspacestore_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity/infra"
	"saasforge.local/backend/internal/testutil"
	"saasforge.local/backend/internal/workspace"
	store "saasforge.local/backend/internal/workspace/repository"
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

func issueInvitation(t *testing.T, s *store.CanonicalStore, owner, workspaceID, email string) string {
	t.Helper()
	var token string
	s.SetInvitationDelivery(func(_ context.Context, _ pgx.Tx, _, _, raw, _, _ string, _ time.Time) error {
		token = raw
		return nil
	})
	_, err := s.IssueTeamInvitation(owner, workspaceID, email, "member", email)
	require.NoError(t, err)
	require.NotEmpty(t, token)
	return token
}

func TestDefaultWorkspaceFollowsMembershipChanges(t *testing.T) {
	pool := workspacePool(t)
	s := store.NewCanonicalStore(pool, infra.WorkspacePreferences{})
	owner := insertWorkspaceUser(t, pool, "owner@example.test")
	first, err := s.EnsureWorkspace(owner)
	require.NoError(t, err)
	second, err := s.CreateWorkspace(owner, "Another", "another")
	require.NoError(t, err)
	const email = "invited@example.test"
	member := insertWorkspaceUser(t, pool, email)
	for _, id := range []string{first.ID, second.WorkspaceID} {
		tok := issueInvitation(t, s, owner, id, email)
		_, err := s.AcceptTeamInvitation(member, tok, id)
		require.NoError(t, err)
		require.Equal(t, first.ID, savedDefault(t, pool, member))
	}
	// A concurrent update can only select the second workspace before removal.
	// Both possible serial orders must leave the first workspace selected.
	_, err = s.SetDefaultWorkspace(member, second.WorkspaceID)
	require.NoError(t, err)
	start := make(chan struct{})
	setErr := make(chan error, 1)
	go func() {
		<-start
		_, err := s.SetDefaultWorkspace(member, second.WorkspaceID)
		setErr <- err
	}()
	close(start)
	require.NoError(t, s.RemoveTeamMember(owner, second.WorkspaceID, member, "0"))
	err = <-setErr
	require.True(t, err == nil || errors.Is(err, workspace.ErrNotFound), "concurrent selection: %v", err)
	require.Equal(t, first.ID, savedDefault(t, pool, member))
	require.NoError(t, s.RemoveTeamMember(owner, first.ID, member, "0"))
	require.Empty(t, savedDefault(t, pool, member))
	personal, err := s.EnsureWorkspace(member)
	require.NoError(t, err)
	require.Equal(t, "owner", personal.Role)
	require.NotEqual(t, first.ID, personal.ID)
}

func TestDefaultWorkspaceConcurrentInitialization(t *testing.T) {
	pool := workspacePool(t)
	s := store.NewCanonicalStore(pool, infra.WorkspacePreferences{})
	user := insertWorkspaceUser(t, pool, "new@example.test")
	type resolved struct {
		space workspace.Workspace
		err   error
	}
	start := make(chan struct{})
	results := make(chan resolved, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			w, err := s.EnsureWorkspace(user)
			results <- resolved{w, err}
		}()
	}
	close(start)
	var expected string
	for i := 0; i < cap(results); i++ {
		got := <-results
		require.NoError(t, got.err)
		if i == 0 {
			expected = got.space.ID
		}
		require.Equal(t, expected, got.space.ID)
	}
	var n int
	require.NoError(t, pool.QueryRow(context.Background(), "SELECT count(*) FROM workspace_members WHERE user_id=$1", user).Scan(&n))
	require.Equal(t, 1, n)
	require.Equal(t, expected, savedDefault(t, pool, user))
}

func TestDefaultWorkspaceRegistrationAndVerificationReuseMembership(t *testing.T) {
	pool := workspacePool(t)
	s := store.NewCanonicalStore(pool, infra.WorkspacePreferences{})
	auth, err := infra.NewPgxAuthService(pool, s)
	require.NoError(t, err)
	owner := insertWorkspaceUser(t, pool, "owner@example.test")
	shared, err := s.EnsureWorkspace(owner)
	require.NoError(t, err)
	const email = "invited@example.test"
	tok := issueInvitation(t, s, owner, shared.ID, email)
	invited, err := auth.RegisterInvited(email, "local-fixture-passphrase", tok, "registration", "")
	require.NoError(t, err)
	require.Equal(t, shared.ID, savedDefault(t, pool, invited.UserID))
	const verifyEmail = "unverified@example.test"
	ctx := context.Background()
	var user string
	require.NoError(t, pool.QueryRow(ctx, "INSERT INTO users(email) VALUES ($1) RETURNING id::text", verifyEmail).Scan(&user))
	_, err = pool.Exec(ctx, "INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'viewer')", shared.ID, user)
	require.NoError(t, err)
	const verifyToken = "fixture-verification-token"
	digest := sha256.Sum256([]byte(verifyToken))
	_, err = pool.Exec(ctx, "INSERT INTO auth_tokens(user_id,email,kind,token_hash,expires_at) VALUES ($1,$2,'verify_email',$3,now()+interval '1 hour')", user, verifyEmail, base64.RawURLEncoding.EncodeToString(digest[:]))
	require.NoError(t, err)
	require.NoError(t, auth.ConsumeEmail(verifyToken, "verify_email", "", time.Now()))
	require.Equal(t, shared.ID, savedDefault(t, pool, user))
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM workspace_members WHERE user_id=$1", user).Scan(&n))
	require.Equal(t, 1, n)
}
