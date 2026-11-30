package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestNativeProviderSimulatorsUsePinnedCredential(t *testing.T) {
	cases := []struct {
		name, model, response, runID string
	}{
		{"openrouter", "openai/gpt-4o-mini", `{"id":"chat-1","choices":[{"message":{"content":"ok"}}]}`, "chat-1"},
		{"replicate", "owner/model", `{"id":"prediction-1","status":"starting"}`, "prediction-1"},
		{"fal.ai", "owner/model", `{"request_id":"request-1","status":"IN_QUEUE"}`, "request-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			adapter, err := NewNative(tc.name, tc.model, "synthetic-secret", roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.Header.Get("Authorization") != map[string]string{"openrouter": "Bearer synthetic-secret", "replicate": "Bearer synthetic-secret", "fal.ai": "Key synthetic-secret"}[tc.name] {
					t.Fatalf("unexpected authorization header")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response)), Header: http.Header{}}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			out, err := adapter.Submit(context.Background(), Input{Payload: []byte(`{"prompt":"hello"}`)})
			if err != nil || out.ProviderRunID != tc.runID {
				t.Fatalf("unexpected simulated submission: %#v %v", out, err)
			}
			if strings.Contains(string(out.Result), "synthetic-secret") {
				t.Fatal("provider secret leaked into result")
			}
		})
	}
}
