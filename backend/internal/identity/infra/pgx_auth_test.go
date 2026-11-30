package infra

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func TestPgxAuthServiceRequiresCanonicalDatabase(t *testing.T) {
	if _, err := NewPgxAuthService(nil, nil); err == nil {
		t.Fatal("expected nil database to be rejected")
	}
}

func TestPgxAuthServiceImplementsAuthPort(t *testing.T) {
	var _ identityusecase.AuthPort
	var _ identityusecase.ProfilePort = (*PgxAuthService)(nil)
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

func TestValidateProfileInputEnforcesCanonicalRevisionLocaleAndLength(t *testing.T) {
	valid := identityusecase.ProfileInput{Nickname: "  用户  ", UILocale: "zh-CN", ExpectedRevision: "0"}
	if err := validateProfileInput(valid); err != nil {
		t.Fatalf("valid profile input rejected: %v", err)
	}
	for _, input := range []identityusecase.ProfileInput{
		{Nickname: "name", UILocale: "zh-CN", ExpectedRevision: "01"},
		{Nickname: "name", UILocale: "en-US", ExpectedRevision: "0"},
		{Nickname: strings.Repeat("a", 81), UILocale: "zh-CN", ExpectedRevision: "0"},
		{Nickname: "line\nfeed", UILocale: "zh-CN", ExpectedRevision: "0"},
	} {
		if err := validateProfileInput(input); err != identityusecase.ErrProfileInvalid {
			t.Fatalf("invalid profile input returned %v for %#v", err, input)
		}
	}
}
