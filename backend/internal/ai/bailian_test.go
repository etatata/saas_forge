package ai

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBailianSubmitUsesRegionalAsyncContract(t *testing.T) {
	var got *http.Request
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"task-1","task_status":"PENDING"},"request_id":"req-1"}`)), Header: make(http.Header)}, nil
	})}
	a, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "secret", Model: "wan2.7-i2v-2026-04-25", HTTPClient: client, CaptureTimeout: time.Second, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	result, err := a.Submit(context.Background(), SubmitRequest{Prompt: "test", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
	if err != nil || result.ExternalID != "task-1" {
		t.Fatalf("submit failed: %#v %v", result, err)
	}
	if got == nil || got.Header.Get("X-DashScope-Async") != "enable" || !strings.HasSuffix(got.URL.Path, "/services/aigc/video-generation/video-synthesis") {
		t.Fatalf("regional async contract missing: %#v", got)
	}
}

func TestBailianQueryFetchesArtifactsAndNormalizesUsage(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if strings.HasSuffix(r.URL.Path, "/tasks/task-1") {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"task-1","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4"},"usage":{"video_seconds":2,"frames":48}}`)), Header: make(http.Header)}, nil
		}
		if r.URL.String() == "https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"video/mp4"}}, Body: io.NopCloser(bytes.NewReader([]byte("mp4-bytes")))}, nil
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
	})}
	a, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "secret", Model: "wan2.7-i2v-2026-04-25", HTTPClient: client, CaptureTimeout: time.Second, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	status, err := a.Query(context.Background(), "task-1")
	if err != nil || status.Status != "SUCCEEDED" || status.OutputURL == "" {
		t.Fatalf("query failed: %#v %v", status, err)
	}
	artifacts, err := a.FetchArtifacts(context.Background(), status)
	if err != nil || len(artifacts) != 1 || string(artifacts[0].Bytes) != "mp4-bytes" || artifacts[0].ContentType != "video/mp4" {
		t.Fatalf("artifact fetch failed: %#v %v", artifacts, err)
	}
	usage, err := a.NormalizeUsage(status)
	if err != nil || usage.Units["video_seconds"] != "2" || usage.Units["frames"] != "48" {
		t.Fatalf("usage normalization failed: %#v %v", usage, err)
	}
	if requests != 2 {
		t.Fatalf("expected one query and one artifact fetch, got %d", requests)
	}
}

func TestBailianAdapterDeclaresOnlyMeasuredCapabilities(t *testing.T) {
	a, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "secret", Model: "wan2.7-i2v-2026-04-25", HTTPClient: http.DefaultClient})
	if err != nil {
		t.Fatal(err)
	}
	capabilities := a.Capabilities()
	if !capabilities.Query || !capabilities.FetchArtifacts || !capabilities.NormalizeUsage || capabilities.Cancel || capabilities.Webhook || capabilities.Stream || capabilities.Idempotency {
		t.Fatalf("unmeasured capabilities must stay disabled: %#v", capabilities)
	}
}
