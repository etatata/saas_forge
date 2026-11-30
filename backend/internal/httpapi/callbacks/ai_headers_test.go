package callbacks

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type versionedWebhookFixture struct {
	calls    int
	provider string
	headers  http.Header
	body     []byte
}

func (f *versionedWebhookFixture) Handle(context.Context, string, string, []byte) error {
	return errors.New("header-aware verifier required")
}

func (f *versionedWebhookFixture) HandleProvider(_ context.Context, provider string, headers http.Header, body []byte) error {
	f.calls++
	f.provider, f.headers, f.body = provider, headers, body
	return nil
}

func TestAIWebhookPreservesRawVerificationInputs(t *testing.T) {
	for _, tc := range []struct {
		provider string
		headers  map[string]string
	}{
		{"replicate", map[string]string{"Webhook-Id": "delivery", "Webhook-Timestamp": "123", "Webhook-Signature": "v1,fixture"}},
		{"fal.ai", map[string]string{"X-Fal-Webhook-Request-Id": "request", "X-Fal-Webhook-User-Id": "user", "X-Fal-Webhook-Timestamp": "123", "X-Fal-Webhook-Signature": "fixture"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			const raw = "{ \"status\": \"OK\" }\r\n"
			fixture := &versionedWebhookFixture{}
			router := NewRouter(Dependencies{AI: fixture})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/ai/"+tc.provider, strings.NewReader(raw))
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, http.StatusAccepted, rec.Code)
			require.Equal(t, 1, fixture.calls)
			require.Equal(t, tc.provider, fixture.provider)
			require.Equal(t, raw, string(fixture.body))
			for key, value := range tc.headers {
				require.Equal(t, value, fixture.headers.Get(key), key)
			}
		})
	}
}

func TestAIWebhookRejectsOversizedPayloadBeforeVerifier(t *testing.T) {
	fixture := &versionedWebhookFixture{}
	router := NewRouter(Dependencies{AI: fixture})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/ai/replicate", strings.NewReader(strings.Repeat("x", (2<<20)+1)))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	require.Zero(t, fixture.calls)
}
