package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func generationConfig(model string, send func(*http.Request) (*http.Response, error), capture EvidenceCapture) BailianGenerationConfig {
	return BailianGenerationConfig{BailianConfig: BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", Model: model, APIKey: "SYNTHETIC_PRIVATE_KEY", HTTPClient: &http.Client{Transport: roundTripFunc(send)}, Capture: capture, CaptureTimeout: time.Second}, RequestTimeout: time.Minute}
}
func generationResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
func TestBailianScriptUsesConfiguredModelAndCapturesOnlySafeParameters(t *testing.T) {
	var captured []EvidenceMetadata
	calls := 0
	cfg := generationConfig("qwen-plus-2025-12-01", func(r *http.Request) (*http.Response, error) {
		calls++
		if len(captured) != 1 || captured[0].MaxOutputTokens != 2048 || captured[0].OutputFormat != "json_object" {
			t.Fatal("actual parameters not captured before sending")
		}
		if r.URL.Path != "/api/v1/services/aigc/text-generation/generation" || r.Header.Get("Authorization") != "Bearer SYNTHETIC_PRIVATE_KEY" {
			t.Fatal("wrong regional protocol")
		}
		var body struct {
			Model      string `json:"model"`
			Parameters struct {
				Thinking bool              `json:"enable_thinking"`
				Format   map[string]string `json:"response_format"`
				Max      int               `json:"max_tokens"`
			} `json:"parameters"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "qwen-plus-2025-12-01" || body.Parameters.Thinking || body.Parameters.Format["type"] != "json_object" || body.Parameters.Max != 2048 {
			t.Fatal("configured model or strict request bounds lost")
		}
		return generationResponse(`{"request_id":"script-request-1","output":{"choices":[{"finish_reason":"stop","message":{"content":"{\"script\":\"synthetic\"}"}}]},"usage":{"input_tokens":123,"output_tokens":45},"secret":"SYNTHETIC_PRIVATE_RESPONSE"}`), nil
	}, func(_ context.Context, _ EvidenceDirection, m EvidenceMetadata) error {
		captured = append(captured, m)
		return nil
	})
	a, e := NewBailianGenerationAdapter(cfg)
	if e != nil {
		t.Fatal(e)
	}
	result, e := a.GenerateScript(context.Background(), ScriptGenerationRequest{Prompt: "SYNTHETIC_PRIVATE_PROMPT JSON", MaxOutputTokens: 2048})
	if e != nil || calls != 1 || result.RequestID != "script-request-1" || string(result.Document) != `{"script":"synthetic"}` || result.Usage.Units["input_tokens"] != "123" {
		t.Fatal("script or exact usage lost", e)
	}
	raw, _ := json.Marshal(captured)
	if len(captured) != 2 || strings.Contains(string(raw), "SYNTHETIC_PRIVATE") {
		t.Fatal("private content crossed evidence boundary")
	}
}
func TestBailianGenerationCaptureFailureAndUnknownSubmissionNeverRetry(t *testing.T) {
	for _, kind := range []string{"missing_capture", "capture_failure", "transport_unknown", "bad_json", "truncated"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			cfg := generationConfig("qwen-plus-2025-12-01", func(*http.Request) (*http.Response, error) {
				calls++
				switch kind {
				case "transport_unknown":
					return nil, errors.New("SYNTHETIC_PRIVATE_NETWORK")
				case "bad_json":
					return generationResponse(`{"request_id":"response-1","output":{"choices":[{"finish_reason":"stop","message":{"content":"not JSON"}}]}}`), nil
				default:
					return generationResponse(`{"request_id":"response-1","output":{"choices":[{"finish_reason":"length","message":{"content":"{}"}}]}}`), nil
				}
			}, func(context.Context, EvidenceDirection, EvidenceMetadata) error {
				if kind == "capture_failure" {
					return errors.New("SYNTHETIC_PRIVATE_CAPTURE")
				}
				return nil
			})
			if kind == "missing_capture" {
				cfg.Capture = nil
			}
			a, e := NewBailianGenerationAdapter(cfg)
			if e != nil {
				t.Fatal(e)
			}
			out, e := a.GenerateScript(context.Background(), ScriptGenerationRequest{Prompt: "JSON synthetic", MaxOutputTokens: 100})
			if e == nil || strings.Contains(e.Error(), "SYNTHETIC_PRIVATE") || len(out.Document) != 0 {
				t.Fatal("failure exposed body or claimed success", e)
			}
			if (kind == "missing_capture" || kind == "capture_failure") && calls != 0 {
				t.Fatal("capture failure sent request")
			}
			if calls > 1 {
				t.Fatal("unsafe automatic retry")
			}
			if kind == "transport_unknown" && !errors.Is(e, ErrSubmissionUnknown) {
				t.Fatal("transport uncertainty became known rejection", e)
			}
		})
	}
}
func TestBailianImageUsesConfiguredSizeAndKeepsTemporaryURLPrivate(t *testing.T) {
	var captured []EvidenceMetadata
	cfg := generationConfig("qwen-image-plus-2026-01-09", func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model      string `json:"model"`
			Parameters struct {
				Size      string `json:"size"`
				N         int    `json:"n"`
				Extend    bool   `json:"prompt_extend"`
				Watermark bool   `json:"watermark"`
			} `json:"parameters"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.URL.Path != "/api/v1/services/aigc/multimodal-generation/generation" || body.Model != "qwen-image-plus-2026-01-09" || body.Parameters.Size != "928*1664" || body.Parameters.N != 1 || body.Parameters.Extend || !body.Parameters.Watermark {
			t.Fatal("image protocol or explicit dimensions lost")
		}
		if len(captured) != 1 || captured[0].ImageWidth != 928 || captured[0].ImageHeight != 1664 {
			t.Fatal("image dimensions not captured")
		}
		return generationResponse(`{"request_id":"image-request-1","output":{"choices":[{"finish_reason":"stop","message":{"content":[{"image":"https://dashscope-result-bj.oss-cn-beijing.aliyuncs.com/synthetic.png?token=SYNTHETIC_PRIVATE_SIGNATURE"}]}}]},"usage":{"image_count":1}}`), nil
	}, func(_ context.Context, _ EvidenceDirection, m EvidenceMetadata) error {
		captured = append(captured, m)
		return nil
	})
	a, e := NewBailianGenerationAdapter(cfg)
	if e != nil {
		t.Fatal(e)
	}
	result, e := a.GenerateImage(context.Background(), ImageGenerationRequest{Prompt: "SYNTHETIC_PRIVATE_PROMPT", Width: 928, Height: 1664})
	if e != nil || result.RequestID != "image-request-1" || result.OutputURL == "" || result.Usage.Units["image_count"] != "1" {
		t.Fatal("image identity or usage lost", e)
	}
	raw, _ := json.Marshal(captured)
	if len(captured) != 2 || strings.Contains(string(raw), "SYNTHETIC_PRIVATE") || strings.Contains(string(raw), "https://") {
		t.Fatal("signed URL entered capture")
	}
}

func TestBailianImageAcceptsOfficialResultDeliveryDomainsAndRejectsForeignURLs(t *testing.T) {
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://dashscope-result-wlcb.oss-cn-wulanchabu.aliyuncs.com/sample.png", true},
		{"https://dashscope-result-bj.oss-accelerate.aliyuncs.com/sample.png", true},
		{"https://arbitrary.oss-cn-beijing.aliyuncs.com/sample.png", false},
		{"https://dashscope-result-bj.oss-cn-beijing.aliyuncs.com.evil.test/sample.png", false},
		{"https://user@dashscope-result-bj.oss-cn-beijing.aliyuncs.com/sample.png", false},
		{"http://dashscope-result-bj.oss-cn-beijing.aliyuncs.com/sample.png", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			cfg := generationConfig("qwen-image-plus-2026-01-09", func(*http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]any{"request_id": "image-delivery-1", "output": map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": []any{map[string]string{"image": tc.url}}}}}}})
				return generationResponse(string(body)), nil
			}, func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil })
			a, e := NewBailianGenerationAdapter(cfg)
			if e != nil {
				t.Fatal(e)
			}
			out, e := a.GenerateImage(context.Background(), ImageGenerationRequest{Prompt: "synthetic", Width: 928, Height: 1664})
			if (e == nil) != tc.allowed {
				t.Fatal("provider output delivery domain misclassified", e)
			}
			if !tc.allowed && out.OutputURL != "" {
				t.Fatal("foreign URL escaped failed validation")
			}
		})
	}
}

func TestBailianGenerationPreservesUnknownWhenResponseCaptureFails(t *testing.T) {
	for _, kind := range []string{"transport", "server_error", "invalid_response"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			cfg := generationConfig("qwen-plus-2025-12-01", func(*http.Request) (*http.Response, error) {
				calls++
				if kind == "transport" {
					return nil, errors.New("SYNTHETIC_PRIVATE_FAILURE")
				}
				if kind == "invalid_response" {
					return generationResponse("not JSON"), nil
				}
				response := generationResponse(`{"request_id":"server-response-1"}`)
				response.StatusCode = 503
				return response, nil
			}, func(_ context.Context, d EvidenceDirection, _ EvidenceMetadata) error {
				if d == EvidenceResponse {
					return errors.New("SYNTHETIC_PRIVATE_CAPTURE")
				}
				return nil
			})
			a, e := NewBailianGenerationAdapter(cfg)
			if e != nil {
				t.Fatal(e)
			}
			out, e := a.GenerateScript(context.Background(), ScriptGenerationRequest{Prompt: "JSON synthetic", MaxOutputTokens: 100})
			if calls != 1 || !errors.Is(e, ErrSubmissionUnknown) || !errors.Is(e, ErrEvidenceUnavailable) || len(out.Document) != 0 || strings.Contains(e.Error(), "SYNTHETIC_PRIVATE") {
				t.Fatal("post-submit uncertainty became preflight capture failure", e)
			}
		})
	}
}
