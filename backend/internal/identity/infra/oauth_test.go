package infra

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOAuthHTTPExchangerValidatesProviderIdentity(t *testing.T) {
	exchanger := NewOAuthHTTPExchanger(map[string]string{"google": "https://oauth.example/exchange"}, &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"subject":"sub-1","email":"user@example.com"}`))}, nil
	})})
	identity, err := exchanger.Exchange(context.Background(), "google", "code", "https://app.example/callback", "verifier")
	if err != nil || identity.Subject != "sub-1" || identity.Email != "user@example.com" {
		t.Fatalf("unexpected OAuth identity: %#v, %v", identity, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }
