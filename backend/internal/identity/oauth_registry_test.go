package identity

import (
	"errors"
	"testing"
	"time"
)

func TestOAuthStateBindsProviderRedirectVerifierAndRevision(t *testing.T) {
	var registry OAuthRegistry
	config := OAuthConfig{Provider: "google", Enabled: true, ClientID: "client", ClientSecretRef: "secret/ref", Issuer: "https://accounts.google.com", RedirectAllowlist: []string{"https://merchant.test/oauth/callback"}}
	if err := registry.Replace(4, config); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	state, revision, err := registry.Begin("google", "https://merchant.test/oauth/callback", "pkce-verifier", now, time.Minute)
	if err != nil || revision != 4 {
		t.Fatalf("begin state = %q %d %v", state, revision, err)
	}
	if err := registry.Consume(state, "google", "https://merchant.test/oauth/callback", "wrong", revision, now.Add(10*time.Second)); !errors.Is(err, ErrOAuthState) {
		t.Fatalf("wrong verifier accepted: %v", err)
	}
	if err := registry.Consume(state, "google", "https://merchant.test/oauth/callback", "pkce-verifier", revision, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := registry.Consume(state, "google", "https://merchant.test/oauth/callback", "pkce-verifier", revision, now.Add(10*time.Second)); !errors.Is(err, ErrOAuthState) {
		t.Fatalf("state was reusable: %v", err)
	}
}
