package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeCredentialUsesAuthenticatedReadOnlyIdentity(t *testing.T) {
	for _, tc := range []struct{ namespace, uri, body string }{
		{"ai-openrouter", "https://openrouter.ai/api/v1/key", `{"data":{"label":"fixture","usage":0}}`},
		{"ai-replicate", "https://api.replicate.com/v1/account", `{"type":"user","username":"fixture"}`},
	} {
		t.Run(tc.namespace, func(t *testing.T) {
			for _, outcome := range []string{"valid", "anonymous", "revoked", "timeout"} {
				t.Run(outcome, func(t *testing.T) {
					client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
						require.Equal(t, tc.uri, req.URL.String())
						require.Equal(t, http.MethodGet, req.Method)
						require.Equal(t, "Bearer fixture", req.Header.Get("Authorization"))
						if outcome == "timeout" {
							return nil, context.DeadlineExceeded
						}
						code, body := http.StatusOK, tc.body
						if outcome == "anonymous" {
							body = `{}`
						}
						if outcome == "revoked" {
							code = http.StatusUnauthorized
						}
						return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
					})}
					err := ProbeCredential(context.Background(), tc.namespace, "fixture", client)
					if outcome == "valid" {
						require.NoError(t, err)
					} else {
						require.Error(t, err)
					}
				})
			}
		})
	}
	t.Run("fal unverifiable inference key", func(t *testing.T) {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Error("unverified fal key must not launch a task")
			return nil, errors.New("unexpected request")
		})}
		require.Error(t, ProbeCredential(context.Background(), "ai-falai", "fixture", client))
	})
}
