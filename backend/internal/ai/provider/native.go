package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var ErrCredentialRejected = errors.New("AI provider rejected the connection credential")
var errResponse = errors.New("invalid AI provider response")
var segment = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._-]*$`)

// Native binds one credential and route model to the provider's fixed HTTPS endpoints.
type Native struct {
	configured
	model, token string
	client       http.Client
}

func NewNative(key, model, token string, transport http.RoundTripper) (*Native, error) {
	if token == "" || (key != "openrouter" && key != "replicate" && key != "fal.ai") {
		return nil, errors.New("AI provider connection unavailable")
	}
	for _, part := range strings.Split(model, "/") {
		if !segment.MatchString(part) {
			return nil, errors.New("invalid AI route model")
		}
	}
	return &Native{configured: configured{key: key}, model: model, token: token, client: http.Client{Transport: transport, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (a *Native) request(ctx context.Context, method, url string, body []byte, authenticated bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, errResponse
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authenticated {
		scheme := "Bearer "
		if a.key == "fal.ai" {
			scheme = "Key "
		}
		req.Header.Set("Authorization", scheme+a.token)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return nil, errors.New("AI provider request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, ErrCredentialRejected
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("AI provider returned HTTP %d", res.StatusCode)
	}
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || !json.Valid(raw) {
		return nil, errResponse
	}
	return raw, nil
}
func (a *Native) Execute(ctx context.Context, input Input) (Output, error) {
	return a.Submit(ctx, input)
}
func (a *Native) Submit(ctx context.Context, input Input) (Output, error) {
	var url string
	body := input.Payload
	switch a.key {
	case "openrouter":
		var in struct {
			Messages json.RawMessage
			Prompt   string
		}
		if json.Unmarshal(body, &in) != nil {
			return Output{}, errResponse
		}
		if len(in.Messages) == 0 {
			in.Messages, _ = json.Marshal([]map[string]string{{"role": "user", "content": in.Prompt}})
		}
		body, _ = json.Marshal(map[string]any{"model": a.model, "messages": in.Messages})
		url = "https://openrouter.ai/api/v1/chat/completions"
	case "replicate":
		url = "https://api.replicate.com/v1/predictions"
		args := map[string]any{"input": json.RawMessage(body)}
		if strings.Count(a.model, "/") == 1 {
			url = "https://api.replicate.com/v1/models/" + a.model + "/predictions"
		} else {
			args["version"] = a.model
		}
		var err error
		body, err = json.Marshal(args)
		if err != nil {
			return Output{}, err
		}
	case "fal.ai":
		url = "https://queue.fal.run/" + a.model
	}
	raw, err := a.request(ctx, http.MethodPost, url, body, true)
	if err != nil {
		return Output{}, err
	}
	return a.decode(raw)
}
func (a *Native) decode(raw []byte) (Output, error) {
	var msg struct {
		ID        string
		RequestID string `json:"request_id"`
		Status    string
		Choices   []json.RawMessage
	}
	if json.Unmarshal(raw, &msg) != nil {
		return Output{}, errResponse
	}
	out := Output{Provider: a.key, ProviderRunID: msg.ID, Result: raw}
	if a.key == "openrouter" {
		if len(msg.Choices) == 0 {
			return Output{}, errResponse
		}
		out.Status = "succeeded"
	} else {
		if a.key == "fal.ai" {
			out.ProviderRunID = msg.RequestID
		}
		switch msg.Status {
		case "starting", "IN_QUEUE":
			out.Status = "queued"
		case "processing", "IN_PROGRESS":
			out.Status = "running"
		case "succeeded", "COMPLETED":
			out.Status = "succeeded"
		case "failed", "canceled", "aborted":
			out.Status = "failed"
		default:
			return Output{}, errResponse
		}
	}
	if !segment.MatchString(out.ProviderRunID) {
		return Output{}, errResponse
	}
	return out, nil
}
func (a *Native) VerifyCallback(ctx context.Context, callback Callback) (CallbackEvent, error) {
	if a.key != "replicate" {
		return CallbackEvent{}, errors.New("provider callback verification is unavailable")
	}
	id, timestamp, signature := callback.Headers["webhook-id"], callback.Headers["webhook-timestamp"], callback.Headers["webhook-signature"]
	if id == "" || timestamp == "" || signature == "" {
		return CallbackEvent{}, errors.New("provider callback signature is missing")
	}
	secretBody, err := a.request(ctx, http.MethodGet, "https://api.replicate.com/v1/webhooks/default/secret", nil, true)
	if err != nil {
		return CallbackEvent{}, err
	}
	var secret struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(secretBody, &secret) != nil || secret.Key == "" {
		return CallbackEvent{}, errResponse
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret.Key, "whsec_"))
	if err != nil {
		return CallbackEvent{}, errResponse
	}
	mac := hmac.New(sha256.New, decoded)
	_, _ = mac.Write([]byte(id + "." + timestamp + "." + string(callback.Payload)))
	expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	valid := false
	for _, candidate := range strings.Fields(signature) {
		if strings.TrimPrefix(candidate, "v1,") == expected {
			valid = true
		}
	}
	if !valid {
		return CallbackEvent{}, errors.New("provider callback signature is invalid")
	}
	var event struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(callback.Payload, &event) != nil || event.ID == "" {
		event.ID = id
	}
	return CallbackEvent{EventID: event.ID, Payload: callback.Payload}, nil
}

func (a *Native) Query(ctx context.Context, id string) (Output, error) {
	if !segment.MatchString(id) {
		return Output{}, errResponse
	}
	var url string
	switch a.key {
	case "replicate":
		url = "https://api.replicate.com/v1/predictions/" + id
	case "fal.ai":
		parts := strings.Split(a.model, "/")
		if len(parts) < 2 {
			return Output{}, errResponse
		}
		url = "https://queue.fal.run/" + strings.Join(parts[:2], "/") + "/requests/" + id + "/status"
	default:
		return Output{}, errors.New("provider has no pending predictions")
	}
	raw, err := a.request(ctx, http.MethodGet, url, nil, true)
	if err != nil {
		return Output{}, err
	}
	out, err := a.decode(raw)
	if err != nil || out.ProviderRunID != id {
		return Output{}, errResponse
	}
	if a.key == "fal.ai" && out.Status == "succeeded" {
		out.Result, err = a.request(ctx, http.MethodGet, strings.TrimSuffix(url, "/status"), nil, true)
	}
	return out, err
}
