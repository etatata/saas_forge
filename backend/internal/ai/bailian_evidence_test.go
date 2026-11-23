package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"
)

func TestBailianCapturesActualParametersBeforeTransportAndResponseSeparately(t *testing.T) {
	var captures []EvidenceMetadata
	var directions []EvidenceDirection
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if len(captures) != 1 || !captures[0].Watermark || captures[0].Duration != 3 || request.Header.Get("Authorization") == "" {
			t.Fatal("capture was not made at the adapted transport boundary")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"synthetic-task-1","task_status":"PENDING"},"request_id":"synthetic-request-1","secret":"SYNTHETIC_PRIVATE_RESPONSE"}`))}, nil
	})}
	adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "SYNTHETIC_PRIVATE_KEY", Model: "synthetic-video-model", HTTPClient: client,
		CaptureTimeout: time.Second, Capture: func(_ context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
			directions = append(directions, direction)
			captures = append(captures, metadata)
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := adapter.Submit(context.Background(), SubmitRequest{Prompt: "SYNTHETIC_PRIVATE_PROMPT", MediaURL: "https://example.test/?token=SYNTHETIC_SIGNATURE", Duration: 3, Resolution: "720P"})
	if err != nil || requests != 1 || result.ExternalID != "synthetic-task-1" || len(captures) != 2 || directions[0] != EvidenceRequest || directions[1] != EvidenceResponse || captures[1].HTTPStatus != 200 {
		t.Fatal("request/response capture missing", err)
	}
	if captures[0].TransportCallID == "" || captures[0].TransportCallID != captures[1].TransportCallID ||
		!captures[0].TransportTiming.IsZero() || captures[1].TransportTiming.From.IsZero() ||
		captures[1].TransportTiming.Before.Before(captures[1].TransportTiming.From) || captures[1].TransportTiming.AsyncState != "pending" {
		t.Fatal("transport timing included request preparation or lost the asynchronous start", captures)
	}
	encoded, err := json.Marshal(captures)
	if err != nil || strings.Contains(string(encoded), "SYNTHETIC_PRIVATE") || strings.Contains(string(encoded), "https://") {
		t.Fatal("secret crossed capture port")
	}
}

func TestBailianCaptureFaultStopsSubmitAndPreservesAlreadyAcceptedIdentity(t *testing.T) {
	for _, failAfterSubmit := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_submit", true: "after_acceptance"}[failAfterSubmit], func(t *testing.T) {
			requests := 0
			adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					requests++
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"synthetic-accepted"}}`))}, nil
				})},
				CaptureTimeout: time.Second, Capture: func(_ context.Context, direction EvidenceDirection, _ EvidenceMetadata) error {
					if direction == EvidenceResponse || !failAfterSubmit {
						return errors.New("SYNTHETIC_PRIVATE_SINK_ERROR")
					}
					return nil
				}})
			if err != nil {
				t.Fatal(err)
			}
			result, err := adapter.Submit(context.Background(), SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
			if !errors.Is(err, ErrEvidenceUnavailable) || strings.Contains(err.Error(), "SYNTHETIC_PRIVATE") {
				t.Fatal("capture fault was not sanitized", err)
			}
			if (!failAfterSubmit && requests != 0) || (failAfterSubmit && (requests != 1 || result.ExternalID != "synthetic-accepted")) {
				t.Fatal("capture fault lost acceptance or submitted again", requests, result)
			}
		})
	}
}

func TestBailianCannotSubmitWithoutCapturePort(t *testing.T) {
	requests := 0
	adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { requests++; return nil, errors.New("unexpected") })}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(context.Background(), SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"}); !errors.Is(err, ErrEvidenceUnavailable) || requests != 0 {
		t.Fatal("missing capture allowed external submission", err)
	}
}

func TestBailianCannotPollOrRetrieveWithoutWorkingCapture(t *testing.T) {
	for _, configured := range []bool{false, true} {
		for _, operation := range []string{"poll", "retrieve"} {
			t.Run(map[bool]string{false: "missing/", true: "failing/"}[configured]+operation, func(t *testing.T) {
				requests := 0
				config := BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
					HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
						requests++
						return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
					})}}
				if configured {
					config.CaptureTimeout = time.Second
					config.Capture = func(context.Context, EvidenceDirection, EvidenceMetadata) error {
						return errors.New("synthetic failure")
					}
				}
				adapter, err := NewBailianAdapter(config)
				if err != nil {
					t.Fatal(err)
				}
				if operation == "poll" {
					_, err = adapter.Query(context.Background(), "synthetic-task")
				} else {
					_, err = adapter.FetchArtifacts(context.Background(), ProviderStatus{ExternalID: "synthetic-task", Status: "SUCCEEDED", OutputURL: "https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4?signature=synthetic"})
				}
				if !errors.Is(err, ErrEvidenceUnavailable) || requests != 0 {
					t.Fatal("capture fault allowed external request", requests, err)
				}
			})
		}
	}
}

func TestBailianRecordsTransportFailuresWithoutRawErrorsOrURLs(t *testing.T) {
	for _, operation := range []string{"submit", "poll", "retrieve"} {
		t.Run(operation, func(t *testing.T) {
			var captures []EvidenceMetadata
			var directions []EvidenceDirection
			adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
				CaptureTimeout: time.Second, Capture: func(_ context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
					directions = append(directions, direction)
					captures = append(captures, metadata)
					return nil
				}, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("SYNTHETIC_PRIVATE_NETWORK_ERROR") })}})
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "submit":
				_, err = adapter.Submit(context.Background(), SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
			case "poll":
				_, err = adapter.Query(context.Background(), "synthetic-task")
			case "retrieve":
				_, err = adapter.FetchArtifacts(context.Background(), ProviderStatus{ExternalID: "synthetic-task", Status: "SUCCEEDED", OutputURL: "https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4?signature=synthetic"})
			}
			if !errors.Is(err, ErrUnavailable) || len(captures) != 2 || directions[1] != map[string]EvidenceDirection{"submit": EvidenceResponse, "poll": EvidencePoll, "retrieve": EvidenceRetrieval}[operation] {
				t.Fatal("transport failure disappeared from evidence", len(captures), err)
			}
			encoded, _ := json.Marshal(captures)
			if strings.Contains(string(encoded), "SYNTHETIC_PRIVATE") || strings.Contains(string(encoded), "https://") || !strings.Contains(string(encoded), `"transportState":"transport_failed"`) || captures[1].HTTPStatus != 0 {
				t.Fatal("transport evidence leaked raw error or invented HTTP response")
			}
		})
	}
}

func TestBailianCanceledTransportStillOffersSafeObservationToDurableCapture(t *testing.T) {
	for _, operation := range []string{"submit", "poll", "retrieve"} {
		t.Run(operation, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			observations := 0
			adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model",
				CaptureTimeout: time.Second, Capture: func(captureContext context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
					if err := captureContext.Err(); err != nil {
						return err
					}
					observations++
					return nil
				}, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					cancel()
					return nil, context.Canceled
				})}})
			if err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "submit":
				_, err = adapter.Submit(ctx, SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
			case "poll":
				_, err = adapter.Query(ctx, "synthetic-task")
			case "retrieve":
				_, err = adapter.FetchArtifacts(ctx, ProviderStatus{ExternalID: "synthetic-task", Status: "SUCCEEDED", OutputURL: "https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4?signature=synthetic"})
			}
			if !errors.Is(err, ErrUnavailable) || observations != 2 {
				t.Fatal("caller cancellation prevented durable post-transport observation", observations, err)
			}
		})
	}
}

func TestBailianPostTransportCaptureHasFiniteBudgetAndKeepsAcceptedIdentity(t *testing.T) {
	adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model", CaptureTimeout: 20 * time.Millisecond,
		Capture: func(ctx context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
			if direction != EvidenceResponse {
				return nil
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Error("post-transport capture is unbounded")
				return errors.New("missing deadline")
			}
			<-ctx.Done()
			return ctx.Err()
		}, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"synthetic-accepted"}}`))}, nil
		})}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := adapter.Submit(context.Background(), SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"})
	if !errors.Is(err, ErrEvidenceUnavailable) || result.ExternalID != "synthetic-accepted" {
		t.Fatal("bounded capture failure lost accepted provider identity", err)
	}
}

func TestBailianAlreadyCanceledRequestCannotPrepareOrSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	captures, requests := 0, 0
	adapter, err := NewBailianAdapter(BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: "synthetic-video-model", CaptureTimeout: time.Second,
		Capture:    func(context.Context, EvidenceDirection, EvidenceMetadata) error { captures++; return nil },
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { requests++; return nil, errors.New("unexpected") })}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(ctx, SubmitRequest{Prompt: "synthetic fixture", MediaURL: "https://example.test/frame.png", Duration: 2, Resolution: "720P"}); !errors.Is(err, ErrEvidenceUnavailable) || captures != 0 || requests != 0 {
		t.Fatal("canceled caller prepared or sent a new request", captures, requests, err)
	}
}

func TestBailianQueryOnlyTimesVerifiedTerminalResults(t *testing.T) {
	for _, test := range []struct {
		name, response, terminal string
		status                   int
	}{
		{"verified", `{"output":{"task_id":"subject","task_status":"SUCCEEDED"}}`, "terminal", 200},
		{"wrong identity", `{"output":{"task_id":"other","task_status":"SUCCEEDED"}}`, "", 200},
		{"unsuccessful HTTP", `{"output":{"task_id":"subject","task_status":"FAILED"}}`, "", 503},
		{"incomplete body", `{"output":{"task_id":"subject","task_status":"FAILED"}`, "", 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			var captured []EvidenceMetadata
			adapter, err := NewBailianAdapter(BailianConfig{
				BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "test-key", Model: "synthetic-video",
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: test.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(test.response))}, nil
				})},
				CaptureTimeout: time.Second, Capture: func(_ context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
					if direction != EvidencePoll {
						t.Fatalf("unexpected evidence direction %s", direction)
					}
					captured = append(captured, metadata)
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := adapter.Query(context.Background(), "subject"); (err == nil) != (test.terminal != "") {
				t.Fatalf("unexpected query error %v", err)
			}
			if len(captured) != 2 || captured[0].TransportCallID == "" || captured[0].TransportCallID != captured[1].TransportCallID ||
				!captured[0].TransportTiming.IsZero() || captured[1].TransportTiming.IsZero() ||
				captured[1].TransportTiming.AsyncState != test.terminal {
				t.Fatal("incorrect terminal proof in timing evidence", captured)
			}
		})
	}
}

func TestBailianSubmitTransportFailureNeedsWriteEvidenceForPendingWait(t *testing.T) {
	for _, wrote := range []bool{false, true} {
		t.Run(map[bool]string{false: "before_write", true: "after_write"}[wrote], func(t *testing.T) {
			var response EvidenceMetadata
			adapter, err := NewBailianAdapter(BailianConfig{
				BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "test-key", Model: "synthetic-video",
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if wrote {
						if trace := httptrace.ContextClientTrace(r.Context()); trace != nil && trace.WroteRequest != nil {
							trace.WroteRequest(httptrace.WroteRequestInfo{})
						}
					}
					return nil, io.ErrUnexpectedEOF
				})},
				CaptureTimeout: time.Second, Capture: func(_ context.Context, direction EvidenceDirection, metadata EvidenceMetadata) error {
					if direction == EvidenceResponse {
						response = metadata
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = adapter.Submit(context.Background(), SubmitRequest{Prompt: "test", MediaURL: "https://example.test/frame.png", Duration: 3, Resolution: "720P"})
			if !errors.Is(err, ErrSubmissionUnknown) {
				t.Fatal("existing reconciliation semantics changed", err)
			}
			want := "unproven"
			if wrote {
				want = "pending"
			}
			if response.TransportTiming.IsZero() || response.TransportTiming.AsyncState != want {
				t.Fatalf("expected transport timing with state %q: %+v", want, response.TransportTiming)
			}
		})
	}
}
