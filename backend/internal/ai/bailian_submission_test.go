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

func TestBailianAsyncUnknownSurvivesEvidenceFailureAndNeverFollowsRedirect(t *testing.T) {
	for _, kind := range []string{"transport", "server", "request timeout", "malformed", "invalid task identity", "redirect"} {
		t.Run(kind, func(t *testing.T) {
			posts := 0
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				posts++
				if posts > 1 {
					t.Fatal("redirect repeated paid request")
				}
				switch kind {
				case "transport":
					return nil, io.ErrUnexpectedEOF
				case "server":
					return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				case "request timeout":
					return &http.Response{StatusCode: 408, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				case "malformed":
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{`)), Request: r}, nil
				case "invalid task identity":
					return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"invalid task key"}}`)), Request: r}, nil
				default:
					return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"https://other.cn-beijing.maas.aliyuncs.com/paid"}}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				}
			})}
			a, e := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "wan2.7-i2v-2026-04-25", HTTPClient: client, CaptureTimeout: time.Second, Capture: func(_ context.Context, d EvidenceDirection, _ EvidenceMetadata) error {
				if d == EvidenceResponse {
					return errors.New("test capture unavailable")
				}
				return nil
			}})
			if e != nil {
				t.Fatal(e)
			}
			_, e = a.Submit(context.Background(), SubmitRequest{Prompt: "synthetic", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
			if !errors.Is(e, ErrEvidenceUnavailable) {
				t.Fatal(e)
			}
			if kind != "redirect" && !errors.Is(e, ErrSubmissionUnknown) {
				t.Fatal("lost uncertain paid submission", e)
			}
			if posts != 1 {
				t.Fatal("external post count", posts)
			}
		})
	}
}

func TestBailianKnownTaskQueryRejectsAnotherTaskAndUntrustedArtifactHost(t *testing.T) {
	calls := 0
	a, e := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "wan2.7-i2v-2026-04-25", HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"other-task","task_status":"SUCCEEDED"},"usage":{}}`))}, nil
	})}, CaptureTimeout: time.Second, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil }})
	if e != nil {
		t.Fatal(e)
	}
	if _, e := a.Query(context.Background(), "original-task"); !errors.Is(e, ErrInvalidProviderOutput) {
		t.Fatal("query accepted another task identity", e)
	}
	if _, e := a.FetchArtifacts(context.Background(), ProviderStatus{ExternalID: "original-task", Status: "SUCCEEDED", OutputURL: "https://untrusted.test/private"}); !errors.Is(e, ErrInvalidConfig) || calls != 1 {
		t.Fatal("provider artifact escaped allowed delivery hosts", calls, e)
	}
}
