package ai

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// Break caught: persistence consumes the network timeout before any HTTP starts,
// even though persistence completes within its own explicitly configured bound.
func TestBailianGenerationPreparationDoesNotConsumeHTTPDeadline(t *testing.T) {
	for _, retrieval := range []bool{false, true} {
		name := "generation"
		if retrieval {
			name = "retrieval"
		}
		t.Run(name, func(t *testing.T) {
			prepared, sent := false, 0
			cfg := generationConfig("qwen-plus-2025-12-01", func(r *http.Request) (*http.Response, error) {
				sent++
				if !prepared || r.Context().Err() != nil {
					t.Fatal("HTTP preceded durable preparation or started expired")
				}
				if retrieval {
					return generationResponse("immutable image bytes"), nil
				}
				return generationResponse(`{"request_id":"bounded-script","output":{"choices":[{"finish_reason":"stop","message":{"content":"{\"script\":\"bounded\"}"}}]}}`), nil
			}, func(ctx context.Context, _ EvidenceDirection, m EvidenceMetadata) error {
				if m.TransportState != "prepared" {
					return nil
				}
				timer := time.NewTimer(60 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-timer.C:
					prepared = true
					return nil
				}
			})
			cfg.RequestTimeout = 20 * time.Millisecond
			adapter, err := NewBailianGenerationAdapter(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if retrieval {
				result, err := adapter.FetchGeneratedImage(context.Background(), ImageGenerationResult{RequestID: "bounded-image", OutputURL: "https://dashscope-test.oss-cn-beijing.aliyuncs.com/image.png"})
				if err != nil || string(result) != "immutable image bytes" {
					t.Fatal("bounded retrieval rejected before HTTP", err)
				}
			} else {
				result, err := adapter.GenerateScript(context.Background(), ScriptGenerationRequest{Prompt: "synthetic JSON", MaxOutputTokens: 100})
				if err != nil || result.RequestID != "bounded-script" || string(result.Document) != `{"script":"bounded"}` {
					t.Fatal("bounded generation rejected before HTTP", err)
				}
			}
			if sent != 1 || !prepared {
				t.Fatal("preparation or single original request lost", sent, prepared)
			}
		})
	}
}

func TestBailianGenerationPreparationStillObeysCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	callerDeadline, _ := ctx.Deadline()
	sent := 0
	cfg := generationConfig("qwen-plus-2025-12-01", func(*http.Request) (*http.Response, error) { sent++; return nil, errors.New("must not send") }, func(ctx context.Context, _ EvidenceDirection, _ EvidenceMetadata) error {
		deadline, ok := ctx.Deadline()
		if !ok || !deadline.Equal(callerDeadline) {
			t.Error("preparation detached or extended the caller deadline")
		}
		<-ctx.Done()
		return ctx.Err()
	})
	adapter, err := NewBailianGenerationAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.GenerateScript(ctx, ScriptGenerationRequest{Prompt: "synthetic JSON", MaxOutputTokens: 100}); !errors.Is(err, ErrEvidenceUnavailable) || sent != 0 || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("caller deadline was detached during preparation", sent, err)
	}
}

func TestBailianGenerationHTTPStillHasOriginalConfiguredDeadline(t *testing.T) {
	sent := 0
	parent, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cfg := generationConfig("qwen-plus-2025-12-01", func(r *http.Request) (*http.Response, error) {
		sent++
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 20*time.Millisecond {
			t.Error("HTTP deadline was enlarged or removed")
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	}, func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil })
	cfg.RequestTimeout = 20 * time.Millisecond
	adapter, err := NewBailianGenerationAdapter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = adapter.GenerateScript(parent, ScriptGenerationRequest{Prompt: "synthetic JSON", MaxOutputTokens: 100}); !errors.Is(err, ErrSubmissionUnknown) || sent != 1 || parent.Err() != nil {
		t.Fatal("HTTP deadline lost original unknown or single submission", sent, err)
	}
}
