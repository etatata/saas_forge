package infra

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOIDCDiscoveryAndExchangeValidateProviderIdentity(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"issuer":"https://issuer.example","authorization_endpoint":"https://issuer.example/auth","token_endpoint":"https://issuer.example/token"`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"subject":"sub","email":"user@example.com","issuer":"https://issuer.example","email_verified":true}`))}, nil
	})}
	provider := OIDCProvider{Issuer: "https://issuer.example", TokenEndpoint: "https://issuer.example/token"}
	provider.ClientID, provider.ClientSecret = "client", "secret-ref"
	identity, err := (OIDCExchanger{Client: client, Secret: func(string) (string, error) { return "secret", nil }}).Exchange(context.Background(), provider, "code", "https://app.example/callback", "verifier")
	if err != nil || identity.Subject != "sub" || identity.Email != "user@example.com" {
		t.Fatalf("exchange failed: %#v %v", identity, err)
	}
}
