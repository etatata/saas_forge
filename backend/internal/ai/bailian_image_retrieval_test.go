package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBailianGeneratedImageRetrievalCapturesBeforeGetAndRejectsOtherHosts(t *testing.T) {
	gets := 0
	captures := []EvidenceMetadata{}
	cfg := BailianGenerationConfig{BailianConfig: BailianConfig{BaseURL: "https://test.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "qwen-image-2.0-2026-03-03", CaptureTimeout: time.Second, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		gets++
		if len(captures) != 1 || captures[0].TransportState != "prepared" {
			t.Fatal("GET preceded durable preparation")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/png"}}, Body: io.NopCloser(strings.NewReader("actual bytes"))}, nil
	})}, Capture: func(_ context.Context, d EvidenceDirection, m EvidenceMetadata) error {
		if d != EvidenceRetrieval {
			t.Fatal(d)
		}
		captures = append(captures, m)
		return nil
	}}, RequestTimeout: time.Minute}
	a, e := NewBailianGenerationAdapter(cfg)
	if e != nil {
		t.Fatal(e)
	}
	image := ImageGenerationResult{RequestID: "original-request", OutputURL: "https://dashscope-test.oss-accelerate.aliyuncs.com/frame.png?signature=synthetic"}
	raw, e := a.FetchGeneratedImage(context.Background(), image)
	if e != nil || string(raw) != "actual bytes" || gets != 1 || len(captures) != 2 || captures[1].RequestID != "original-request" {
		t.Fatal("retrieval evidence lost", gets, len(captures), e)
	}
	image.OutputURL = "https://untrusted.test/private"
	if _, e := a.FetchGeneratedImage(context.Background(), image); !errors.Is(e, ErrInvalidConfig) || gets != 1 {
		t.Fatal("untrusted artifact host fetched", e)
	}
}
func TestBailianGeneratedImageRetrievalDoesNotGetWhenCaptureFails(t *testing.T) {
	gets := 0
	a, e := NewBailianGenerationAdapter(BailianGenerationConfig{BailianConfig: BailianConfig{BaseURL: "https://test.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "qwen-image-2.0-2026-03-03", CaptureTimeout: time.Second, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { gets++; return nil, io.ErrUnexpectedEOF })}, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error {
		return errors.New("test unavailable")
	}}, RequestTimeout: time.Minute})
	if e != nil {
		t.Fatal(e)
	}
	if _, e := a.FetchGeneratedImage(context.Background(), ImageGenerationResult{RequestID: "original-request", OutputURL: "https://dashscope-test.oss-accelerate.aliyuncs.com/frame.png"}); !errors.Is(e, ErrEvidenceUnavailable) || gets != 0 {
		t.Fatal("artifact fetched without evidence", gets, e)
	}
}
