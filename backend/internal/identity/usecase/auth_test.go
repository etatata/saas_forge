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
	session, err := service.Login("user@example.com", "password", now)
	if err != nil {
		t.Fatal(err)
	}
	service.RevokeSession(session.ID)
	if _, ok := service.ValidateSession(session.ID, now); ok {
		t.Fatal("revoked session should be invalid")
	}
}
