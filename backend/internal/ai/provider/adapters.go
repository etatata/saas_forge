package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type configured struct{ key string }

func (p configured) Key() string { return p.key }
func (p configured) Execute(_ context.Context, input Input) (Output, error) {
	return Output{Provider: p.key, ProviderRunID: "queued", Status: "queued", Result: input.Payload}, nil
}
func (p configured) Submit(ctx context.Context, input Input) (Output, error) {
	return p.Execute(ctx, input)
}
func (p configured) Query(context.Context, string) (Output, error) {
	return Output{Provider: p.key, Status: "unknown"}, nil
}
func (p configured) Cancel(context.Context, string) error { return nil }
func (p configured) VerifyCallback(_ context.Context, callback Callback) (CallbackEvent, error) {
	return CallbackEvent{Payload: callback.Payload}, nil
}
func (p configured) GetResult(context.Context, string) ([]byte, error) { return nil, nil }
func (p configured) NormalizeUsage(payload []byte) (Usage, error) {
	return normalizeUsage(payload)
}
func (p configured) ClassifyError(err error) ErrorClass { return classifyError(err) }

func OpenRouter() Adapter { return configured{key: "openrouter"} }
func Replicate() Adapter  { return configured{key: "replicate"} }
func FalAI() Adapter      { return configured{key: "fal.ai"} }
func Bailian() Adapter    { return configured{key: "bailian"} }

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

func BailianHTTP(endpoint, apiKey string, client *http.Client) Adapter {
	return HTTPAdapter{ProviderKey: "bailian", Endpoint: endpoint, APIKey: apiKey, Client: client}
}

func (a HTTPAdapter) Key() string { return a.ProviderKey }

func (a HTTPAdapter) Submit(ctx context.Context, input Input) (Output, error) {
	return a.Execute(ctx, input)
}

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

func (a HTTPAdapter) Query(ctx context.Context, providerRunID string) (Output, error) {
	body, status, headers, err := a.request(ctx, http.MethodGet, "/"+providerRunID, nil)
	if err != nil {
		return Output{Provider: a.ProviderKey, Status: "failed", RetryableError: status >= http.StatusInternalServerError}, err
	}
	return Output{Provider: a.ProviderKey, ProviderRunID: headers.Get("X-Provider-Run-ID"), Status: responseStatus(status), Result: body, RetryableError: status >= http.StatusInternalServerError}, nil
}

func (a HTTPAdapter) Cancel(ctx context.Context, providerRunID string) error {
	_, status, _, err := a.request(ctx, http.MethodDelete, "/"+providerRunID, nil)
	if err != nil {
		return err
	}
	if status >= http.StatusBadRequest {
		return fmt.Errorf("provider cancel returned status %d", status)
	}
	return nil
}

func (a HTTPAdapter) VerifyCallback(_ context.Context, callback Callback) (CallbackEvent, error) {
	if len(callback.Payload) == 0 || callback.Signature == "" {
		return CallbackEvent{}, fmt.Errorf("provider callback payload and signature are required")
	}
	mac := hmac.New(sha256.New, []byte(a.APIKey))
	_, _ = mac.Write(callback.Payload)
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(callback.Signature)), []byte(expected)) != 1 {
		return CallbackEvent{}, fmt.Errorf("provider callback signature is invalid")
	}
	var event struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(callback.Payload, &event); err != nil {
		return CallbackEvent{}, err
	}
	return CallbackEvent{EventID: event.ID, Payload: callback.Payload}, nil
}

func (a HTTPAdapter) GetResult(ctx context.Context, providerRunID string) ([]byte, error) {
	output, err := a.Query(ctx, providerRunID)
	if err != nil {
		return nil, err
	}
	return output.Result, nil
}

func (a HTTPAdapter) NormalizeUsage(payload []byte) (Usage, error) { return normalizeUsage(payload) }

func (a HTTPAdapter) ClassifyError(err error) ErrorClass {
	if err == nil {
		return ""
	}
	if strings.Contains(strings.ToLower(err.Error()), "status 5") || strings.Contains(strings.ToLower(err.Error()), "timeout") {
		return ErrorRetryable
	}
	if strings.Contains(strings.ToLower(err.Error()), "status 4") {
		return ErrorPermanent
	}
	return classifyError(err)
}

func (a HTTPAdapter) request(ctx context.Context, method, suffix string, payload []byte) ([]byte, int, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.Endpoint, "/")+suffix, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, nil, err
	}
	if len(payload) > 0 {
		request.Header.Set("Content-Type", "application/json")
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
		return nil, 0, nil, err
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(response.Body)
	if readErr != nil {
		return nil, response.StatusCode, response.Header, readErr
	}
	if response.StatusCode >= http.StatusBadRequest {
		return body, response.StatusCode, response.Header, fmt.Errorf("provider returned status %d", response.StatusCode)
	}
	return body, response.StatusCode, response.Header, nil
}

func responseStatus(status int) string {
	if status >= 200 && status < 300 {
		if status == http.StatusOK {
			return "succeeded"
		}
		return "queued"
	}
	return "failed"
}

func normalizeUsage(payload []byte) (Usage, error) {
	var raw struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
		CostMinor    int64 `json:"cost_minor"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Usage{}, err
	}
	if raw.InputTokens < 0 || raw.OutputTokens < 0 || raw.CostMinor < 0 {
		return Usage{}, fmt.Errorf("usage values cannot be negative")
	}
	return Usage{InputTokens: raw.InputTokens, OutputTokens: raw.OutputTokens, CostMinor: raw.CostMinor}, nil
}
