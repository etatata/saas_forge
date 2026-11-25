package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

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
