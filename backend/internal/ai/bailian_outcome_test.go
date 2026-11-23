package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A contradictory HTTP status cannot prove that a returned task was not accepted.
func TestBailianSubmitRetainsTaskIdentityOnContradictoryHTTPStatus(t *testing.T) {
	for _, status := range []int{302, 400, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			posts := 0
			adapter, err := NewBailianAdapter(BailianConfig{
				BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
				CaptureTimeout: time.Second, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil },
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					posts++
					response := generationResponse(`{"request_id":"gateway-1","output":{"task_id":"original-task-1","task_status":"PENDING"}}`)
					response.StatusCode = status
					return response, nil
				})},
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := adapter.Submit(context.Background(), SubmitRequest{Prompt: "synthetic", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
			if !errors.Is(err, ErrSubmissionUnknown) || out.ExternalID != "original-task-1" || out.RequestID != "gateway-1" || posts != 1 {
				t.Fatalf("lost uncertain acceptance: %+v, posts=%d, err=%v", out, posts, err)
			}
		})
	}
}

// A nominal success without a usable correlation ID cannot release an unknown hold.
func TestBailianSynchronousSuccessWithoutRequestIDRemainsUnknown(t *testing.T) {
	for _, requestID := range []string{"", "invalid id"} {
		t.Run(requestID, func(t *testing.T) {
			for _, model := range []string{"qwen-plus-2025-12-01", "qwen-image-2.0-2026-03-03"} {
				var responseState string
				posts := 0
				cfg := generationConfig(model, func(*http.Request) (*http.Response, error) {
					posts++
					return generationResponse(fmt.Sprintf(`{"request_id":%q,"output":{"choices":[{"finish_reason":"stop","message":{"content":"{}"}}]}}`, requestID)), nil
				}, func(_ context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
					if direction == EvidenceResponse {
						responseState = metadata.ProviderState
					}
					return nil
				})
				adapter, err := NewBailianGenerationAdapter(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if model == "qwen-plus-2025-12-01" {
					_, err = adapter.GenerateScript(context.Background(), ScriptGenerationRequest{Prompt: "synthetic JSON", MaxOutputTokens: 100})
				} else {
					_, err = adapter.GenerateImage(context.Background(), ImageGenerationRequest{Prompt: "synthetic", Width: 928, Height: 1664})
				}
				if !errors.Is(err, ErrSubmissionUnknown) || responseState != "UNKNOWN" || posts != 1 {
					t.Fatalf("uncorrelated %s response became terminal: state=%s, posts=%d, err=%v", model, responseState, posts, err)
				}
			}
		})
	}
}
