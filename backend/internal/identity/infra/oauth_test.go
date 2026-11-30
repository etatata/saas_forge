package infra

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestOAuthAuthorizationURL(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const callback = "https://app.example/en-US/oauth/callback"
	for _, endpoint := range []string{"https://id.example/authorize", "http://127.0.0.1:8123/authorize"} {
		p := OAuthAuthorization{Endpoint: endpoint, ClientID: "client", Scope: "openid email"}
		target, err := p.URL(callback, verifier, "state")
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("response_type") != "code" || q.Get("client_id") != "client" || q.Get("scope") != p.Scope || q.Get("redirect_uri") != callback || q.Get("state") != "state" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" || strings.Contains(target, verifier) {
			t.Fatal("invalid authorization parameters")
		}
	}
	for _, endpoint := range []string{"http://oauth.example/authorize", "https://user@id.example/auth", "/authorize", "https://id.example/auth#fragment"} {
		p := OAuthAuthorization{Endpoint: endpoint, ClientID: "client"}
		if _, err := p.URL(callback, verifier, "state"); err == nil {
			t.Error("accepted invalid endpoint", endpoint)
		}
	}
}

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
