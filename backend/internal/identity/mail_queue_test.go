package identity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestProvisionAdminRollsBackWhenChallengeCannotBeQueued(t *testing.T) {
	s, _ := fixture(t)
	if _, err := fixtureDB(t, s).Exec("ALTER TABLE identity_mail_outbox ADD CONSTRAINT synthetic_failure CHECK(false)"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProvisionAdmin(context.Background(), "rollback@example.test", fixturePassword, nil); err == nil {
		t.Fatal("provision succeeded without verification challenge")
	}
	var n int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM admin_users WHERE email='rollback@example.test'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed provision left an unreachable account")
	}
}
func TestMailRetriesThenClearsEncryptedCredential(t *testing.T) {
	s, now := fixture(t)
	seedMerchant(t, s)
	mail := &captureSender{fail: true}
	s.cfg.Sender = mail
	ctx := context.Background()
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	var encrypted []byte
	if err := fixtureDB(t, s).QueryRow("SELECT encrypted_message FROM identity_mail_outbox").Scan(&encrypted); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encrypted), "owner@example.test") || strings.Contains(string(encrypted), "token=") {
		t.Fatal("mail credential stored in plaintext")
	}
	for i := 0; i < 3; i++ {
		if n, err := s.ProcessMailBatch(ctx); n != 0 || !errors.Is(err, ErrDelivery) {
			t.Fatalf("failed send=%d,%v", n, err)
		}
		*now = now.Add(3 * time.Minute)
	}
	var state string
	var attempts, length int
	if err := fixtureDB(t, s).QueryRow("SELECT state,attempts,octet_length(encrypted_message) FROM identity_mail_outbox").Scan(&state, &attempts, &length); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || attempts != 3 || length != 0 {
		t.Fatalf("unbounded retry or retained credential: %s,%d,%d", state, attempts, length)
	}
}
func TestMailLeaseRecoversAfterCrashAndObsoleteChallengesCannotSend(t *testing.T) {
	s, now := fixture(t)
	seedMerchant(t, s)
	mail := &captureSender{}
	s.cfg.Sender = mail
	ctx := context.Background()
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE identity_mail_outbox SET state='sending',lease_owner='crashed',lease_until=$1,attempts=1", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ProcessMailBatch(ctx); n != 0 || err != nil {
		t.Fatal("active lease was stolen")
	}
	*now = now.Add(2 * time.Minute)
	if n, err := s.ProcessMailBatch(ctx); n != 1 || err != nil {
		t.Fatalf("expired lease did not recover: %d,%v", n, err)
	}
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE merchant_users SET status='disabled'"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ProcessMailBatch(ctx); n != 0 {
		t.Fatal("disabled account sent mail")
	}
}

func TestExpiredOnlyMailQueueCommitsCleanup(t *testing.T) {
	s, now := fixture(t)
	seedMerchant(t, s)
	s.cfg.Sender = &captureSender{}
	if err := s.RequestEmail(context.Background(), Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * time.Minute)
	if n, err := s.ProcessMailBatch(context.Background()); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	var state string
	var length int
	if err := fixtureDB(t, s).QueryRow("SELECT state,octet_length(encrypted_message) FROM identity_mail_outbox").Scan(&state, &length); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || length != 0 {
		t.Fatal("empty poll rolled back expired credential cleanup")
	}
}

func TestProvisionEnrollmentWriteFailureRollsBackAccount(t *testing.T) {
	s, _ := fixture(t)
	_, err := s.ProvisionAdminPersisted(context.Background(), "disk-full@example.test", fixturePassword, nil, func(Enrollment) error { return errors.New("synthetic disk full") })
	if err == nil {
		t.Fatal("enrollment failure ignored")
	}
	var n int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM admin_users WHERE email='disk-full@example.test'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed enrollment write left inaccessible admin")
	}
}
