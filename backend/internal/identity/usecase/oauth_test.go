package usecase

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"
)

func TestBeginOAuthAcceptsGoogleAndGitHub(t *testing.T) {
	service := NewAuthService()
	for _, provider := range []string{"google", "github"} {
		if _, err := service.BeginOAuth(provider, "https://app.example.com/callback", "verifier", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestValidatePKCE(t *testing.T) {
	verifier := "verifier"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if !ValidatePKCE(verifier, challenge) {
		t.Fatal("valid PKCE challenge was rejected")
	}
	if ValidatePKCE("wrong", challenge) {
		t.Fatal("invalid PKCE challenge was accepted")
	}
}

func TestCompleteOAuthCreatesVerifiedUserAndConsumesState(t *testing.T) {
	now := time.Now()
	service := NewAuthService()
	state, err := service.BeginOAuth("google", "https://app.example.com/callback", "verifier", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteOAuth(state, "google", "https://app.example.com/callback", "verifier", "oauth@example.com", now); err != nil {
		t.Fatal(err)
	}
	if _, ok := service.identities["google:oauth@example.com"]; !ok {
		t.Fatal("oauth identity was not persisted")
	}
	if _, err := service.CompleteOAuth(state, "google", "https://app.example.com/callback", "verifier", "oauth@example.com", now); err != ErrTokenConsumed {
		t.Fatalf("expected consumed state, got %v", err)
	}
}
