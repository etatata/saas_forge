package infra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

type OAuthAuthorization struct {
	Endpoint string
	ClientID string
	Scope    string
}

func (p OAuthAuthorization) URL(redirectURI, verifier, state string) (string, error) {
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || p.ClientID == "" || redirectURI == "" || verifier == "" || state == "" {
		return "", errors.New("invalid OAuth authorization configuration")
	}
	loopback := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", errors.New("OAuth authorization endpoint requires HTTPS")
	}
	challenge := sha256.Sum256([]byte(verifier))
	params := u.Query()
	params.Set("response_type", "code")
	params.Set("client_id", p.ClientID)
	params.Set("scope", p.Scope)
	params.Set("redirect_uri", redirectURI)
	params.Set("state", state)
	params.Set("code_challenge_method", "S256")
	params.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	u.RawQuery = params.Encode()
	return u.String(), nil
}

type OAuthHTTPExchanger struct {
	Endpoints map[string]string
	Client    *http.Client
}

func NewOAuthHTTPExchanger(endpoints map[string]string, client *http.Client) *OAuthHTTPExchanger {
	copy := make(map[string]string, len(endpoints))
	for provider, endpoint := range endpoints {
		copy[provider] = strings.TrimRight(endpoint, "/")
	}
	return &OAuthHTTPExchanger{Endpoints: copy, Client: client}
}

func (e *OAuthHTTPExchanger) Exchange(ctx context.Context, provider, code, redirectURI, codeVerifier string) (identityusecase.ProviderIdentity, error) {
	if e == nil || code == "" || redirectURI == "" || codeVerifier == "" {
		return identityusecase.ProviderIdentity{}, errors.New("oauth code exchange parameters are required")
	}
	endpoint := e.Endpoints[provider]
	if endpoint == "" {
		return identityusecase.ProviderIdentity{}, errors.New("oauth provider is not configured")
	}
	body, err := json.Marshal(map[string]string{"code": code, "redirect_uri": redirectURI, "code_verifier": codeVerifier})
	if err != nil {
		return identityusecase.ProviderIdentity{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return identityusecase.ProviderIdentity{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return identityusecase.ProviderIdentity{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return identityusecase.ProviderIdentity{}, fmt.Errorf("oauth provider returned status %d", response.StatusCode)
	}
	var identity identityusecase.ProviderIdentity
	if err := json.NewDecoder(response.Body).Decode(&identity); err != nil {
		return identityusecase.ProviderIdentity{}, err
	}
	if strings.TrimSpace(identity.Subject) == "" || strings.TrimSpace(identity.Email) == "" {
		return identityusecase.ProviderIdentity{}, errors.New("oauth provider identity is incomplete")
	}
	return identity, nil
}
