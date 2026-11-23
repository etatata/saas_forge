package provider

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
)

type configured struct{ key string }

func (p configured) Key() string { return p.key }
func (p configured) Execute(_ context.Context, input Input) (Output, error) {
	return Output{Provider: p.key, ProviderRunID: "queued", Status: "queued", Result: input.Payload}, nil
}

func OpenRouter() Adapter { return configured{key: "openrouter"} }
func Replicate() Adapter  { return configured{key: "replicate"} }
func FalAI() Adapter      { return configured{key: "fal.ai"} }

type HTTPAdapter struct {
	ProviderKey string
	Endpoint    string
	APIKey      string
	Client      *http.Client
}

func OpenRouterHTTP(endpoint, apiKey string, client *http.Client) Adapter {
	return HTTPAdapter{ProviderKey: "openrouter", Endpoint: endpoint, APIKey: apiKey, Client: client}
}
func ReplicateHTTP(endpoint, apiKey string, client *http.Client) Adapter {
	return HTTPAdapter{ProviderKey: "replicate", Endpoint: endpoint, APIKey: apiKey, Client: client}
}
func FalAIHTTP(endpoint, apiKey string, client *http.Client) Adapter {
	return HTTPAdapter{ProviderKey: "fal.ai", Endpoint: endpoint, APIKey: apiKey, Client: client}
}

func (a HTTPAdapter) Key() string { return a.ProviderKey }

func (a HTTPAdapter) Execute(ctx context.Context, input Input) (Output, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(input.Payload))
	if err != nil {
		return Output{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return Output{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return Output{}, err
	}
	if response.StatusCode >= http.StatusBadRequest {
		return Output{Provider: a.ProviderKey, Status: "failed", RetryableError: response.StatusCode >= 500}, fmt.Errorf("provider returned status %d", response.StatusCode)
	}
	status := "queued"
	if response.StatusCode == http.StatusOK {
		status = "succeeded"
	}
	return Output{Provider: a.ProviderKey, ProviderRunID: response.Header.Get("X-Provider-Run-ID"), Status: status, Result: body}, nil
}

func (a HTTPAdapter) Cancel(ctx context.Context, providerRunID string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, a.Endpoint+"/"+providerRunID, nil)
	if err != nil {
		return err
	}
	if a.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("provider cancel returned status %d", response.StatusCode)
	}
	return nil
}
