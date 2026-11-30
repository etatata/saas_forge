package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

var errUnverified = errors.New("provider credential could not be verified")

// ProbeCredential sends credentials only to a fixed authenticated identity endpoint.
func ProbeCredential(ctx context.Context, namespace, key string, client *http.Client) error {
	endpoints := map[string]string{"ai-openrouter": "https://openrouter.ai/api/v1/key", "ai-replicate": "https://api.replicate.com/v1/account"}
	endpoint, ok := endpoints[namespace]
	if !ok || key == "" {
		return errUnverified
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errUnverified
	}
	req.Header.Set("Authorization", "Bearer "+key)
	var transport http.RoundTripper
	if client != nil {
		transport = client.Transport
	}
	safeClient := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := safeClient.Do(req)
	if err != nil {
		return errUnverified
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errUnverified
	}
	var proof struct {
		Data     *struct{ Label string }
		Username string
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&proof); err != nil {
		return errUnverified
	}
	if namespace == "ai-openrouter" && proof.Data != nil && proof.Data.Label != "" {
		return nil
	}
	if namespace == "ai-replicate" && proof.Username != "" {
		return nil
	}
	return errUnverified
}
