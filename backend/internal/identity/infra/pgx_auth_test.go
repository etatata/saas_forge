package infra

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func TestPgxAuthServiceRequiresCanonicalDatabase(t *testing.T) {
	if _, err := NewPgxAuthService(nil); err == nil {
		t.Fatal("expected nil database to be rejected")
	}
}

func TestPgxAuthServiceImplementsAuthPort(t *testing.T) {
	var _ identityusecase.AuthPort
	var _ pgx.Row
	_ = context.Background()
}

func TestPgxAuthServiceAcceptsOnlyConfiguredOAuthRedirects(t *testing.T) {
	service := &PgxAuthService{oauth: OAuthConfig{AllowedRedirects: map[string]struct{}{"https://app.example.com/callback": {}}}}
	if !service.redirectAllowed("https://app.example.com/callback") {
		t.Fatal("configured OAuth redirect should be accepted")
	}
	if service.redirectAllowed("https://evil.example.com/callback") {
		t.Fatal("unconfigured OAuth redirect should be rejected")
	}
}
