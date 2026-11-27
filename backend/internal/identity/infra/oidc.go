package infra

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

type OIDCProvider struct {
	Issuer                string
	ClientID              string
	ClientSecret          string
	AuthorizationEndpoint string
	TokenEndpoint         string
	UserInfoEndpoint      string
}

type OIDCDiscovery struct{ Client *http.Client }

func (d OIDCDiscovery) Discover(ctx context.Context, issuer string) (OIDCProvider, error) {
	if issuer == "" {
		return OIDCProvider{}, errors.New("OIDC issuer is required")
	}
	base := strings.TrimRight(issuer, "/") + "/.well-known/openid-configuration"
	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
	if err != nil {
		return OIDCProvider{}, errors.New("OIDC discovery failed")
	}
	resp, err := client.Do(req)
	if err != nil {
		return OIDCProvider{}, errors.New("OIDC discovery failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OIDCProvider{}, errors.New("OIDC discovery failed")
	}
	var doc struct {
		Issuer                string `json:"issuer"`
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		UserinfoEndpoint      string `json:"userinfo_endpoint"`
	}
	raw, readErr := io.ReadAll(resp.Body)
	if readErr != nil || json.Unmarshal(raw, &doc) != nil || doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return OIDCProvider{}, errors.New("OIDC discovery response invalid")
	}
	if doc.Issuer != "" && strings.TrimRight(doc.Issuer, "/") != strings.TrimRight(issuer, "/") {
		return OIDCProvider{}, errors.New("OIDC discovery issuer mismatch")
	}
	return OIDCProvider{Issuer: doc.Issuer, AuthorizationEndpoint: doc.AuthorizationEndpoint, TokenEndpoint: doc.TokenEndpoint, UserInfoEndpoint: doc.UserinfoEndpoint}, nil
}

type OIDCExchanger struct {
	Client *http.Client
	Secret func(string) (string, error)
}

func (e OIDCExchanger) Exchange(ctx context.Context, provider OIDCProvider, code, redirectURI, verifier string) (identityusecase.ProviderIdentity, error) {
	if provider.TokenEndpoint == "" || provider.ClientID == "" || code == "" || redirectURI == "" || verifier == "" || e.Secret == nil {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC exchange parameters are required")
	}
	secret, err := e.Secret(provider.ClientSecret)
	if err != nil || secret == "" {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC client secret unavailable")
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {provider.ClientID}, "client_secret": {secret}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC exchange failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC exchange failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC exchange failed")
	}
	var identity struct {
		Subject, Email string
		Issuer         string `json:"issuer"`
		EmailVerified  bool   `json:"email_verified"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&identity); err != nil || identity.Subject == "" || identity.Email == "" || !identity.EmailVerified || identity.Issuer != provider.Issuer {
		return identityusecase.ProviderIdentity{}, errors.New("OIDC identity validation failed")
	}
	return identityusecase.ProviderIdentity{Subject: identity.Subject, Email: identity.Email}, nil
}
