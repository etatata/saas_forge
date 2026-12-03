package identity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"net/url"
	"saasforge.local/backend/internal/testutil"
)

const fixturePassword = "a-local-test-passphrase"

func fixture(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db := testutil.MigratedDatabase(t)
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	s, err := newSQLFixtureService(t, db, Config{AllowedPermissions: []string{"admin.manage", "catalog.read", "content.read"}, Key: []byte(strings.Repeat("K", 32)), OperatorRef: "test:operator", UserOrigin: "https://user.test", AdminOrigin: "https://admin.test", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	registerFixtureDB(t, s, db)
	return s, &now
}
func seedUser(t *testing.T, s *Service) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(fixturePassword), 12)
	if err != nil {
		t.Fatal(err)
	}
	id := "00000000-0000-0000-0000-000000000001"
	_, err = fixtureDB(t, s).Exec(`INSERT INTO users(id,email,password_hash,email_verified_at) VALUES ($1,'owner@example.test',$2,$3)`, id, string(hash), s.cfg.Now())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Removing the per-domain session lookup or fresh status check must break this test.
func TestUserSessionIsolationLogoutAndDisable(t *testing.T) {
	s, _ := fixture(t)
	id := seedUser(t, s)
	ctx := context.Background()
	session, token, err := s.Login(ctx, User, "OWNER@example.test", fixturePassword, "", "client-1")
	if err != nil {
		t.Fatal(err)
	}
	if session.UserID != id || session.IdentityDomain != User {
		t.Fatalf("wrong session: %+v", session)
	}
	if _, err := s.Authenticate(ctx, Admin, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("user session entered admin domain")
	}
	if _, err := s.Authenticate(ctx, User, token); err != nil {
		t.Fatal(err)
	}
	var digest string
	if err := fixtureDB(t, s).QueryRow("SELECT token_digest FROM sessions").Scan(&digest); err != nil {
		t.Fatal(err)
	}
	if digest == token || strings.Contains(digest, token) {
		t.Fatal("raw session persisted")
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE users SET status='disabled' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, User, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("disabled account retained access")
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE users SET status='active' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, User, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, User, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("logout retained access")
	}
}

// A stolen password alone, repeated OTP, or stale verification must not authorize admin actions.
func TestAdminMFAReplayPermissionRefreshAndStepUp(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	enrollment, err := s.ProvisionAdmin(ctx, "admin@example.test", fixturePassword, []string{"price.publish"})
	if err != nil && !errors.Is(err, ErrDelivery) {
		t.Fatal(err)
	}
	u, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal(err)
	}
	secret := u.Query().Get("secret")
	if secret == "" {
		t.Fatal("missing MFA enrollment")
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *now, enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, Admin, "admin@example.test", fixturePassword, "", "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("admin entered without MFA")
	}
	code, err := totp.GenerateCode(secret, *now)
	if err != nil {
		t.Fatal(err)
	}
	session, token, err := s.Login(ctx, Admin, "admin@example.test", fixturePassword, code, "client")
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Permissions) != 1 || session.Permissions[0] != "price.publish" {
		t.Fatal("wrong initial permissions")
	}
	if err := s.RequireFresh(ctx, session); !errors.Is(err, ErrReauthentication) {
		t.Fatal("ordinary login bypassed explicit step-up")
	}
	if _, _, err := s.Login(ctx, Admin, "admin@example.test", fixturePassword, code, "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("replayed OTP created session")
	}
	*now = now.Add(30 * time.Second)
	code, _ = totp.GenerateCode(secret, *now)
	if err := s.Reauthenticate(ctx, session, fixturePassword, code); err != nil {
		t.Fatal(err)
	}
	if err := s.RequireFresh(ctx, session); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(6 * time.Minute)
	if err := s.RequireFresh(ctx, session); !errors.Is(err, ErrReauthentication) {
		t.Fatal("stale step-up retained access")
	}
	permissions, _ := json.Marshal([]string{})
	if _, err := fixtureDB(t, s).Exec("UPDATE admin_users SET permissions=$1 WHERE id=$2", permissions, enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	current, err := s.Authenticate(ctx, Admin, token)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.Permissions) != 0 {
		t.Fatal("session cached revoked permission")
	}
	var ciphertext []byte
	if err := fixtureDB(t, s).QueryRow("SELECT mfa_ciphertext FROM admin_users WHERE id=$1", enrollment.UserID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ciphertext), secret) {
		t.Fatal("MFA secret persisted unencrypted")
	}
}

func TestAdminMFAReauthenticationDoesNotRequirePassword(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	enrollment, err := s.ProvisionAdmin(ctx, "code-only@example.test", fixturePassword, []string{"price.publish"})
	if err != nil && !errors.Is(err, ErrDelivery) {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *now, enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(u.Query().Get("secret"), *now)
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := s.Login(ctx, Admin, "code-only@example.test", fixturePassword, code, "client")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(30 * time.Second)
	code, err = totp.GenerateCode(u.Query().Get("secret"), *now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReauthenticateAdminMFA(ctx, session, code); err != nil {
		t.Fatal(err)
	}
	if err := s.RequireFresh(ctx, session); err != nil {
		t.Fatal(err)
	}
}

// Bad and missing users must share the same public credential error and be bounded.
func TestLoginFailureDoesNotEnumerateAndIsRateLimited(t *testing.T) {
	s, _ := fixture(t)
	seedUser(t, s)
	ctx := context.Background()
	for _, email := range []string{"owner@example.test", "missing@example.test"} {
		for range 5 {
			if _, _, err := s.Login(ctx, User, email, "wrong-password", "", "same-client"); !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("credential failure mismatch: %v", err)
			}
		}
		if _, _, err := s.Login(ctx, User, email, "wrong-password", "", "same-client"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("unbounded login failures: %v", err)
		}
	}
}

// Password changes must invalidate every issued session, not only the active browser.
func TestPasswordChangeRevokesSessions(t *testing.T) {
	s, _ := fixture(t)
	seedUser(t, s)
	ctx := context.Background()
	session, first, err := s.Login(ctx, User, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := s.Login(ctx, User, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(ctx, session, "incorrect", "a-new-test-passphrase"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("wrong current password changed credentials")
	}
	if err := s.ChangePassword(ctx, session, fixturePassword, "a-new-test-passphrase"); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{first, second} {
		if _, err := s.Authenticate(ctx, User, token); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal("old session survived password change")
		}
	}
}

func TestAuthenticatedSessionTimestampsRemainUTCOnWire(t *testing.T) {
	s, _ := fixture(t)
	seedUser(t, s)
	ctx := context.Background()
	session, token, err := s.Login(ctx, User, "owner@example.test", fixturePassword, "", "wire-client")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Reauthenticate(ctx, session, fixturePassword, ""); err != nil {
		t.Fatal(err)
	}
	current, err := s.Authenticate(ctx, User, token)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["expiresAt"] != "2026-11-08T00:00:00Z" || fields["reauthenticatedAt"] != "2026-11-07T12:00:00Z" {
		t.Fatal("session timestamps violated UTC wire contract", fields["expiresAt"], fields["reauthenticatedAt"])
	}
}
