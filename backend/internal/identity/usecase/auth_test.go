package usecase

import (
	"testing"
	"time"
)

func TestMagicLinkIsSingleUse(t *testing.T) {
	now := time.Now()
	service := NewAuthService()
	if _, err := service.Register("user@example.com", "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	verification, err := service.RequestEmailVerification("user@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyEmail(verification, now); err != nil {
		t.Fatal(err)
	}
	token, err := service.RequestMagicLink("user@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ConsumeMagicLink(token, now); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ConsumeMagicLink(token, now); err != ErrTokenConsumed {
		t.Fatalf("expected consumed token error, got %v", err)
	}
}

func TestRevokedSessionIsInvalid(t *testing.T) {
	now := time.Now()
	service := NewAuthService()
	if _, err := service.Register("user@example.com", "password"); err != nil {
		t.Fatal(err)
	}
	verification, err := service.RequestEmailVerification("user@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyEmail(verification, now); err != nil {
		t.Fatal(err)
	}
	session, err := service.Login("user@example.com", "password", now)
	if err != nil {
		t.Fatal(err)
	}
	service.RevokeSession(session.ID)
	if _, ok := service.ValidateSession(session.ID, now); ok {
		t.Fatal("revoked session should be invalid")
	}
}

func TestUnverifiedUserCannotLoginUntilEmailIsConsumed(t *testing.T) {
	now := time.Now()
	service := NewAuthService()
	if _, err := service.Register("pending@example.com", "password"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login("pending@example.com", "password", now); err != ErrEmailVerificationRequired {
		t.Fatalf("expected email verification error, got %v", err)
	}
	token, err := service.RequestEmailVerification("pending@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyEmail(token, now); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login("pending@example.com", "password", now); err != nil {
		t.Fatalf("verified user should be allowed to login, got %v", err)
	}
}

func TestUnverifiedUserWithWrongPasswordGetsInvalidCredentials(t *testing.T) {
	service := NewAuthService()
	if _, err := service.Register("pending@example.com", "password"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login("pending@example.com", "wrong-password", time.Now()); err != ErrInvalidCredentials {
		t.Fatalf("expected invalid credentials for wrong password, got %v", err)
	}
}

func TestRegisterWithKeyIsIdempotent(t *testing.T) {
	service := NewAuthService()
	first, err := service.RegisterWithKey("retry@example.com", "password", "same-key", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.RegisterWithKey("retry@example.com", "password", "same-key", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Email != second.Email || first.Verified != second.Verified {
		t.Fatalf("retry returned a different registration: first=%#v second=%#v", first, second)
	}
	if _, err := service.RegisterWithKey("retry@example.com", "different", "same-key", "127.0.0.1"); err != ErrConflict {
		t.Fatalf("expected conflicting retry to fail, got %v", err)
	}
}
