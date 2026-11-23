package identity

import (
	"context"
	"errors"
	"fmt"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A source change must not reset the victim account's password/MFA failure budget.
func TestLoginLimitsAccountAcrossClientsAndSourceAcrossEmails(t *testing.T) {
	s, _ := fixture(t)
	seedMerchant(t, s)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, _, err := s.Login(ctx, Merchant, "owner@example.test", "incorrect", "", fmt.Sprintf("source-%d", i)); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Login(ctx, Merchant, "owner@example.test", "incorrect", "", "new-source"); !errors.Is(err, ErrRateLimited) {
		t.Fatal("rotating source bypassed account budget")
	}
	for i := 0; i < 20; i++ {
		if _, _, err := s.Login(ctx, Merchant, fmt.Sprintf("missing-%d@example.test", i), "incorrect", "", "shared-source"); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Login(ctx, Merchant, "other@example.test", "incorrect", "", "shared-source"); !errors.Is(err, ErrRateLimited) {
		t.Fatal("rotating email bypassed source budget")
	}
}

// Current-password checking must not be an unthrottled alternate login endpoint.
func TestReauthenticationAndPasswordChangeShareFailureBudget(t *testing.T) {
	s, _ := fixture(t)
	seedMerchant(t, s)
	ctx := context.Background()
	session, _, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		var err error
		if i%2 == 0 {
			err = s.Reauthenticate(ctx, session, "incorrect", "")
		} else {
			err = s.ChangePassword(ctx, session, "incorrect", "a-new-test-passphrase")
		}
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatal(err)
		}
	}
	if err := s.ChangePassword(ctx, session, fixturePassword, "a-new-test-passphrase"); !errors.Is(err, ErrRateLimited) {
		t.Fatal("password change bypassed shared failure budget")
	}
}

// An accidentally mismatched Session object must not change another account's password.
func TestPasswordChangeBindsSessionToUser(t *testing.T) {
	s, _ := fixture(t)
	seedMerchant(t, s)
	ctx := context.Background()
	session, _, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(fixturePassword), 12)
	target := "00000000-0000-0000-0000-000000000002"
	if _, err := fixtureDB(t, s).Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,'other@example.test',$2,$3)", target, string(hash), s.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	session.UserID = target
	if err := s.ChangePassword(ctx, session, fixturePassword, "a-new-test-passphrase"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("session changed another user's password")
	}
}

type captureSender struct {
	messages []Message
	fail     bool
}

func (m *captureSender) Send(_ context.Context, message Message) error {
	m.messages = append(m.messages, message)
	if m.fail {
		return errors.New("synthetic delivery failure")
	}
	return nil
}
func emailToken(t *testing.T, m *captureSender) string {
	t.Helper()
	if len(m.messages) == 0 {
		t.Fatal("no challenge available to its intended email recipient")
	}
	words := strings.Fields(m.messages[len(m.messages)-1].Text)
	u, err := url.Parse(words[len(words)-1])
	if err != nil {
		t.Fatal(err)
	}
	token := u.Query().Get("token")
	if token == "" {
		t.Fatal("recipient cannot use challenge")
	}
	return token
}

// Mail possession, domain, expiry and one-time consumption must bind account recovery.
func TestEmailRecoveryRevokesSessionsAndRejectsReplay(t *testing.T) {
	s, _ := fixture(t)
	seedMerchant(t, s)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	_, token, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	challenge := emailToken(t, mail)
	if err := s.ConsumeEmail(ctx, Admin, "reset_password", challenge, "a-new-test-passphrase"); !errors.Is(err, ErrInvalid) {
		t.Fatal("recovery token crossed identity domain")
	}
	if err := s.ConsumeEmail(ctx, Merchant, "reset_password", challenge, "a-new-test-passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, Merchant, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("recovery kept old session alive")
	}
	if err := s.ConsumeEmail(ctx, Merchant, "reset_password", challenge, "yet-another-passphrase"); !errors.Is(err, ErrInvalid) {
		t.Fatal("recovery token was reusable")
	}
	if _, _, err := s.Login(ctx, Merchant, "owner@example.test", "a-new-test-passphrase", "", "client"); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryExpiryUnverifiedEmailAndFailedDelivery(t *testing.T) {
	s, now := fixture(t)
	id := seedMerchant(t, s)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	expired := emailToken(t, mail)
	*now = now.Add(31 * time.Minute)
	if err := s.ConsumeEmail(ctx, Merchant, "reset_password", expired, "a-new-test-passphrase"); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired recovery accepted")
	}
	mail.fail = true
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if sent, err := s.ProcessMailBatch(ctx); sent != 0 || !errors.Is(err, ErrDelivery) {
		t.Fatal("delivery failure was reported as sent")
	}
	if err := s.ConsumeEmail(ctx, Merchant, "reset_password", emailToken(t, mail), "a-new-test-passphrase"); !errors.Is(err, ErrInvalid) {
		t.Fatal("failed delivery left usable challenge")
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE merchant_users SET email_verified_at=NULL WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal("unverified email response enumerated account")
	}
	if err := s.RequestEmail(ctx, Merchant, "missing@example.test", "reset_password"); err != nil {
		t.Fatal("missing email response enumerated account")
	}
}

// Each identity domain links to its own console pages; admin pages live under /admin on the admin host.
func TestEmailLinksOpenTheirDomainPages(t *testing.T) {
	s, _ := fixture(t)
	seedMerchant(t, s)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	link := func() string {
		t.Helper()
		if _, err := s.ProcessMailBatch(ctx); err != nil {
			t.Fatal(err)
		}
		words := strings.Fields(mail.messages[len(mail.messages)-1].Text)
		return words[len(words)-1]
	}
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if got := link(); !strings.HasPrefix(got, "https://merchant.test/reset-password?token=") {
		t.Fatalf("merchant recovery link = %q", got)
	}
	if _, err := s.ProvisionAdmin(ctx, "admin@example.test", fixturePassword, []string{}); err != nil {
		t.Fatal(err)
	}
	if got := link(); !strings.HasPrefix(got, "https://admin.test/admin/verify-email?token=") {
		t.Fatalf("admin verification link = %q", got)
	}
	if err := s.ConsumeEmail(ctx, Admin, "verify_email", emailToken(t, mail), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestEmail(ctx, Admin, "admin@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if got := link(); !strings.HasPrefix(got, "https://admin.test/admin/reset-password?token=") {
		t.Fatalf("admin recovery link = %q", got)
	}
}

// Password recovery must preserve the second factor rather than turn email into an MFA bypass.
func TestAdminVerifiedEmailRecoveryPreservesMFA(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	enrollment, err := s.ProvisionAdmin(ctx, "admin@example.test", fixturePassword, []string{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ConsumeEmail(ctx, Admin, "verify_email", emailToken(t, mail), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestEmail(ctx, Admin, "admin@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.ConsumeEmail(ctx, Admin, "reset_password", emailToken(t, mail), "a-new-test-passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, Admin, "admin@example.test", "a-new-test-passphrase", "", "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("email recovery disabled MFA")
	}
	u, _ := url.Parse(enrollment.URI)
	code, _ := totp.GenerateCode(u.Query().Get("secret"), *now)
	if _, _, err := s.Login(ctx, Admin, "admin@example.test", "a-new-test-passphrase", code, "client"); err != nil {
		t.Fatal(err)
	}
}

func TestAdminPasswordChangeRechecksFreshnessAfterLockWait(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	e, err := s.ProvisionAdmin(ctx, "admin@example.test", fixturePassword, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureDB(t, s).Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *now, e.UserID); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(e.URI)
	code, _ := totp.GenerateCode(u.Query().Get("secret"), *now)
	session, _, err := s.Login(ctx, Admin, "admin@example.test", fixturePassword, code, "client")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(30 * time.Second)
	code, _ = totp.GenerateCode(u.Query().Get("secret"), *now)
	if err := s.Reauthenticate(ctx, session, fixturePassword, code); err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(now.Unix())
	s.cfg.Now = func() time.Time { return time.Unix(clock.Load(), 0) }
	tx, err := fixtureDB(t, s).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT id FROM admin_users WHERE id=$1 FOR UPDATE", e.UserID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- s.ChangePassword(ctx, session, fixturePassword, "new-test-passphrase") }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		if err := fixtureDB(t, s).QueryRow("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%FROM admin_users WHERE id=$1 FOR UPDATE%')").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("password change did not reach lock wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	clock.Add(6 * 60)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrReauthentication) {
		t.Fatal("stale MFA accepted after lock wait", err)
	}
}
