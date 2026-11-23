package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func inviteForTest(t *testing.T, s *Service, email string) (RegistrationInvitation, string) {
	t.Helper()
	mail := &captureSender{}
	s.cfg.Sender = mail
	invite, err := s.IssueRegistrationInvite(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	return invite, emailToken(t, mail)
}
func TestInvitedRegistrationIsAtomicVerifiedAndHasNoUnconfiguredGift(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	invite, token := inviteForTest(t, s, "INVITED@example.test")
	again, err := s.IssueRegistrationInvite(ctx, "invited@example.test")
	if err != nil || again.ID != invite.ID {
		t.Fatal("duplicate issue created another invite", err)
	}
	result, err := s.RegisterInvited(ctx, "invited@example.test", fixturePassword, token, "first-key", "client")
	if err != nil {
		t.Fatal(err)
	}
	if result.InitialAllowance != "not_configured" || result.EligibilityEventID == "" {
		t.Fatal("unconfigured gift was fabricated")
	}
	replay, err := s.RegisterInvited(ctx, "invited@example.test", fixturePassword, token, "first-key", "client")
	if err != nil || replay != result {
		t.Fatal("recovery changed account or attribution", err)
	}
	if _, err := s.RegisterInvited(ctx, "invited@example.test", "a-different-passphrase", token, "first-key", "client"); !errors.Is(err, ErrConflict) {
		t.Fatal("replayed invitation changed credentials", err)
	}
	session, _, err := s.Login(ctx, Merchant, "invited@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal("email possession was not verified", err)
	}
	w, err := s.WorkspaceService(session).GetWorkspace(ctx, workspaceActor(session), result.WorkspaceID)
	if err != nil || w.Role != "owner" {
		t.Fatal("registration has no stable default owner", err)
	}
	var users, spaces, events int
	if err := fixtureDB(t, s).QueryRow("SELECT (SELECT count(*) FROM merchant_users),(SELECT count(*) FROM workspaces),(SELECT count(*) FROM onboarding_eligibility_events)").Scan(&users, &spaces, &events); err != nil {
		t.Fatal(err)
	}
	if users != 1 || spaces != 1 || events != 1 {
		t.Fatal("registration retry duplicated effects", users, spaces, events)
	}
	if _, err := s.Authenticate(ctx, Admin, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("invitation became admin session")
	}
}
func TestRegistrationRejectsMissingUndeliveredExpiredRevokedOrWrongEmail(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	if _, err := s.RegisterInvited(ctx, "x@example.test", fixturePassword, strings.Repeat("x", 43), "key", "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("open signup accepted", err)
	}
	inv, err := s.IssueRegistrationInvite(ctx, "x@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE identity_mail_outbox SET state='failed',encrypted_message=''::bytea"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeRegistrationInvite(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	_, token := inviteForTest(t, s, "x@example.test")
	if _, err := s.RegisterInvited(ctx, "other@example.test", fixturePassword, token, "key", "other"); !errors.Is(err, ErrInvalid) {
		t.Fatal("invitation was not email-bound", err)
	}
	*now = now.Add(7 * 24 * time.Hour)
	if _, err := s.RegisterInvited(ctx, "x@example.test", fixturePassword, token, "key", "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired invitation accepted", err)
	}
	inv, token = inviteForTest(t, s, "y@example.test")
	if err := s.RevokeRegistrationInvite(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterInvited(ctx, "y@example.test", fixturePassword, token, "key", "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("revoked invitation accepted", err)
	}
	var users int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM merchant_users").Scan(&users); err != nil || users != 0 {
		t.Fatal("invalid invitation created account", err)
	}
}
func TestRegistrationConcurrentRecoveryAndAuditFailure(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	_, token := inviteForTest(t, s, "concurrent@example.test")
	if _, err := fixtureDB(t, s).Exec("ALTER TABLE identity_audit ADD CONSTRAINT reject_registration CHECK(action <> 'merchant_registered') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterInvited(ctx, "concurrent@example.test", fixturePassword, token, "key", "client"); err == nil {
		t.Fatal("registration ignored audit failure")
	}
	var count int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM merchant_users").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed registration left partial account", err)
	}
	if _, err := fixtureDB(t, s).Exec("ALTER TABLE identity_audit DROP CONSTRAINT reject_registration"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan RegistrationResult, 3)
	failures := make(chan error, 3)
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.RegisterInvited(ctx, "concurrent@example.test", fixturePassword, token, "key", "client")
			if e != nil {
				failures <- e
			} else {
				results <- r
			}
		}()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	first := ""
	for result := range results {
		if first != "" && first != result.UserID {
			t.Fatal("concurrent registration produced multiple users")
		}
		first = result.UserID
	}
}

func TestRegistrationDeliveryFailureCanRecoverWithoutPartialAccount(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	mail := &captureSender{fail: true}
	s.cfg.Sender = mail
	invite, err := s.IssueRegistrationInvite(ctx, "delivery@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := s.ProcessMailBatch(ctx); sent != 0 || !errors.Is(err, ErrDelivery) {
		t.Fatal("SMTP failure reported delivery", sent, err)
	}
	token := emailToken(t, mail)
	if _, err := s.RegisterInvited(ctx, "delivery@example.test", fixturePassword, token, "key", "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("undelivered invitation created account", err)
	}
	var count int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM merchant_users").Scan(&count); err != nil || count != 0 {
		t.Fatal("undelivered invitation left account", err)
	}
	*now = now.Add(2 * time.Minute)
	mail.fail = false
	if sent, err := s.ProcessMailBatch(ctx); sent != 1 || err != nil {
		t.Fatal("failed email did not recover", sent, err)
	}
	if _, err := s.RegisterInvited(ctx, "delivery@example.test", fixturePassword, token, "key", "client"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeRegistrationInvite(ctx, invite.ID); !errors.Is(err, ErrConflict) {
		t.Fatal("revocation rewrote accepted registration", err)
	}
}
func TestRegistrationIssuanceRequiresOperatorAndRollsBackWithOutbox(t *testing.T) {
	s, _ := fixture(t)
	s.cfg.Sender = &captureSender{}
	ctx := context.Background()
	s.cfg.OperatorRef = ""
	if _, err := s.IssueRegistrationInvite(ctx, "guard@example.test"); !errors.Is(err, ErrForbidden) {
		t.Fatal("uncontrolled issuance allowed", err)
	}
	if err := s.RevokeRegistrationInvite(ctx, NewID()); !errors.Is(err, ErrForbidden) {
		t.Fatal("uncontrolled revocation allowed", err)
	}
	s.cfg.OperatorRef = "test:operator"
	if _, err := fixtureDB(t, s).Exec("ALTER TABLE identity_audit ADD CONSTRAINT fail_invite_issue CHECK(action <> 'registration_invite_issued') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IssueRegistrationInvite(ctx, "guard@example.test"); err == nil {
		t.Fatal("issuance ignored audit failure")
	}
	var invitations, messages int
	if err := fixtureDB(t, s).QueryRow("SELECT (SELECT count(*) FROM registration_invitations),(SELECT count(*) FROM identity_mail_outbox)").Scan(&invitations, &messages); err != nil || invitations != 0 || messages != 0 {
		t.Fatal("failed issuance left invite or delivery", invitations, messages, err)
	}
}

func TestBootstrapInvitationReceiptMatchesDatabaseRoundtrip(t *testing.T) {
	s, now := fixture(t)
	*now = now.Add(123456789 * time.Nanosecond)
	s.cfg.Sender = &captureSender{}
	ctx := context.Background()
	first, err := s.IssueRegistrationInvite(ctx, "precision@example.test")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.IssueRegistrationInvite(ctx, "precision@example.test")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(again)
	if !bytes.Equal(a, b) {
		t.Fatal("bootstrap invitation receipt changed after database roundtrip")
	}
}
