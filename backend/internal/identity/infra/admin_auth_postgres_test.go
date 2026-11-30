package infra

import (
	"context"
	"crypto/rand"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/testutil"
)

type adminMailbox struct{ link string }

func (m *adminMailbox) Send(_ context.Context, message identity.Message) error {
	_, m.link, _ = strings.Cut(message.Text, "\n")
	return nil
}

func TestCanonicalAdminCredentialsPersistAndRevoke(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema))
	config, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	key := make([]byte, 32)
	_, err = rand.Read(key)
	require.NoError(t, err)
	now := time.Now().UTC()
	mailbox := &adminMailbox{}
	cfg := identity.Config{Now: func() time.Time { return now }, Key: key, AdminOrigin: "https://admin.example.test", UserOrigin: "https://user.example.test", OperatorRef: "fixture", AllowedPermissions: []string{"user.read"}, Sender: mailbox}
	service, err := NewAdminAuthService(pool, cfg)
	require.NoError(t, err)
	const email = "local-operator@example.test"
	const password = "local-fixture-password"
	enrollment, err := service.ProvisionAdmin(ctx, email, password, []string{"user.read"})
	require.NoError(t, err)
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
	operations, err := NewPgxAuthService(pool)
	require.NoError(t, err)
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
