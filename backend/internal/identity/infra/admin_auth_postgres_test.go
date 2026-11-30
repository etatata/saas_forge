package infra

import (
	"context"
	"crypto/rand"
	"database/sql"
	"testing/fstest"

	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/testutil"
	migrations "saasforge.local/backend/migrations-saasforge"
)

type adminMailbox struct{ link string }

func (m *adminMailbox) Send(_ context.Context, message identity.Message) error {
	_, m.link, _ = strings.Cut(message.Text, "\n")
	return nil
}

func TestCanonicalAdminCredentialsPersistAndRevoke(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	pool := adminFixturePool(t, db)
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	now := time.Now().UTC()
	mailbox := &adminMailbox{}
	cfg := identity.Config{Now: func() time.Time { return now }, Key: key, AdminOrigin: "https://admin.example.test", UserOrigin: "https://user.example.test", OperatorRef: "fixture", AllowedPermissions: []string{"admin.manage", "user.read"}, Sender: mailbox}
	service, err := NewAdminAuthService(pool, cfg)
	require.NoError(t, err)
	const email = "local-operator@example.test"
	const password = "local-fixture-password"
	enrollment, err := service.ProvisionAdmin(ctx, email, password, []string{"admin.manage"})
	require.NoError(t, err)
	_, err = service.ProvisionAdmin(ctx, email, "unused-duplicate-password", nil)
	require.ErrorIs(t, err, identity.ErrConflict)
	n, err := service.ProcessMailBatch(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	link, err := url.Parse(mailbox.link)
	require.NoError(t, err)
	require.Equal(t, "/admin/zh-CN/verify-email", link.Path)
	verify := link.Query().Get("token")
	require.NoError(t, service.ConsumeEmail(ctx, identity.Admin, "verify_email", verify, ""))
	require.ErrorIs(t, service.ConsumeEmail(ctx, identity.Admin, "verify_email", verify, ""), identity.ErrInvalid)
	authKey, err := otp.NewKeyFromURL(enrollment.URI)
	require.NoError(t, err)
	code, err := totp.GenerateCode(authKey.Secret(), now)
	require.NoError(t, err)
	session, token, err := service.Login(ctx, identity.Admin, email, password, code, "local")
	require.NoError(t, err)
	detail, err := service.GetAdmin(ctx, session, session.UserID)
	require.NoError(t, err)
	require.Equal(t, email, detail.Account.Email)
	require.NotNil(t, detail.Account.LastLoginAt)
	require.NotEmpty(t, detail.Audit)
	_, err = pool.Exec(ctx, "INSERT INTO admin_users(email) VALUES ($1)", "directory-second@example.test")
	require.NoError(t, err)
	page, err := service.ListAdmins(ctx, session, "", 1)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.NotNil(t, page.PageInfo.NextCursor)
	second, err := service.ListAdmins(ctx, session, *page.PageInfo.NextCursor, 1)
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.NotEqual(t, page.Items[0].ID, second.Items[0].ID)
	_, err = service.ListAdmins(ctx, session, "invalid", 20)
	require.ErrorIs(t, err, identity.ErrInvalid)
	_, _, err = service.Login(ctx, identity.Admin, email, password, code, "local")
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
	reopened, err := NewAdminAuthService(pool, cfg)
	require.NoError(t, err)
	_, err = reopened.Authenticate(ctx, identity.Admin, token)
	require.NoError(t, err)
	_, err = reopened.Authenticate(ctx, identity.User, token)
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(authKey.Secret(), now)
	require.NoError(t, err)
	require.NoError(t, reopened.Reauthenticate(ctx, session, password, code))
	require.NoError(t, reopened.RequireFresh(ctx, session))
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(authKey.Secret(), now)
	require.NoError(t, err)
	_, otherToken, err := reopened.Login(ctx, identity.Admin, email, password, code, "local")
	require.NoError(t, err)
	operations := &PgxAuthService{db: pool}
	fresh, err := operations.AdminSessionFresh(ctx, otherToken, session.UserID)
	require.NoError(t, err)
	require.False(t, fresh, "step-up belongs only to the reauthenticated session")
	fresh, err = operations.AdminSessionFresh(ctx, token, session.UserID)
	require.NoError(t, err)
	require.True(t, fresh)
	require.NoError(t, reopened.RequestEmail(ctx, identity.Admin, email, "reset_password"))
	n, err = reopened.ProcessMailBatch(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	reset, err := url.Parse(mailbox.link)
	require.NoError(t, err)
	require.Equal(t, "/admin/zh-CN/reset-password", reset.Path)
	require.NoError(t, reopened.ConsumeEmail(ctx, identity.Admin, "reset_password", reset.Query().Get("token"), "replacement-local-password"))
	_, err = reopened.Authenticate(ctx, identity.Admin, otherToken)
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
	require.NoError(t, reopened.Logout(ctx, identity.Admin, token))
	_, err = reopened.Authenticate(ctx, identity.Admin, token)
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
}

func adminFixturePool(t *testing.T, db *sql.DB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema))
	config, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestLegacyAdminUpgradesAndEnrollsOnce(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	entries, err := migrations.Files.ReadDir(".")
	require.NoError(t, err)
	early := fstest.MapFS{}
	for _, entry := range entries {
		if entry.Name() >= "0025" {
			continue
		}
		data, err := migrations.Files.ReadFile(entry.Name())
		require.NoError(t, err)
		early[entry.Name()] = &fstest.MapFile{Data: data, Mode: 0444}
	}
	require.NoError(t, database.Migrate(ctx, db, early))
	const email = "legacy-operator@example.test"
	var id string
	require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO admin_users(email,permissions) VALUES ($1,'["user.read"]') RETURNING id::text`, email).Scan(&id))
	_, err = db.ExecContext(ctx, `INSERT INTO admin_users(email,enabled) VALUES ('disabled@example.test', false)`)
	require.NoError(t, err)
	require.NoError(t, database.Migrate(ctx, db, migrations.Files))
	pool := adminFixturePool(t, db)
	key := make([]byte, 32)
	_, err = rand.Read(key)
	require.NoError(t, err)
	now := time.Now().UTC()
	mailbox := &adminMailbox{}
	cfg := identity.Config{Now: func() time.Time { return now }, Key: key, AdminOrigin: "https://admin.example.test", UserOrigin: "https://user.example.test", Sender: mailbox}
	unauthorised, err := NewAdminAuthService(pool, cfg)
	require.NoError(t, err)
	require.ErrorIs(t, unauthorised.InviteLegacyAdmin(ctx, email), identity.ErrForbidden)
	cfg.OperatorRef = "upgrade-operator"
	service, err := NewAdminAuthService(pool, cfg)
	require.NoError(t, err)
	require.ErrorIs(t, service.InviteLegacyAdmin(ctx, "disabled@example.test"), identity.ErrConflict)
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- service.InviteLegacyAdmin(ctx, email) }()
	}
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, identity.ErrConflict)
	var audits int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM identity_audit WHERE target_id=$1 AND action='admin_mfa_enrollment_invite' AND details->>'operatorRef'=$2`, id, cfg.OperatorRef).Scan(&audits))
	require.Equal(t, 1, audits)
	n, err := service.ProcessMailBatch(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	u, err := url.Parse(mailbox.link)
	require.NoError(t, err)
	require.Equal(t, "/admin/zh-CN/activate", u.Path)
	const password = "replacement-fixture-password"
	token := u.Query().Get("token")
	enrollment, err := service.StartAdminActivation(ctx, token)
	require.NoError(t, err)
	code, err := totp.GenerateCode(enrollment.Secret, now)
	require.NoError(t, err)
	require.NoError(t, service.CompleteAdminActivation(ctx, token, password, code, "source"))
	require.ErrorIs(t, service.InviteLegacyAdmin(ctx, email), identity.ErrConflict)
	now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(enrollment.Secret, now)
	require.NoError(t, err)
	session, _, err := service.Login(ctx, identity.Admin, email, password, code, "source")
	require.NoError(t, err)
	require.Equal(t, id, session.UserID)
	require.Equal(t, []string{"user.read"}, session.Permissions)
	_, err = service.ListAdmins(ctx, session, "", 20)
	require.ErrorIs(t, err, identity.ErrForbidden)
	_, err = service.GetAdmin(ctx, session, session.UserID)
	require.ErrorIs(t, err, identity.ErrForbidden)
}
