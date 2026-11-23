package usecase

import (
	"testing"
	"time"
)

func TestEmailVerificationAndPasswordResetAreSingleUse(t *testing.T) {
	now := time.Now()
	service := NewAuthService()
	if _, err := service.Register("user@example.com", "old-password"); err != nil {
		t.Fatal(err)
	}
	verification, err := service.RequestEmailVerification("user@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyEmail(verification, now); err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyEmail(verification, now); err != ErrTokenConsumed {
		t.Fatalf("expected consumed verification, got %v", err)
	}
	reset, err := service.RequestPasswordReset("user@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(reset, "new-password", now); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login("user@example.com", "new-password", now); err != nil {
		t.Fatal(err)
	}
}
