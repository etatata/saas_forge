package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestHTTPAdapterSendsAuthorizationAndReturnsProviderRunID(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("missing auth header")
		}
		return &http.Response{StatusCode: http.StatusAccepted, Header: http.Header{"X-Provider-Run-Id": []string{"run-1"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}
	adapter := HTTPAdapter{ProviderKey: "openrouter", Endpoint: "https://provider.example/run", APIKey: "secret", Client: client}
	output, err := adapter.Execute(context.Background(), Input{Payload: []byte(`{"input":"hello"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if output.ProviderRunID != "run-1" || output.Status != "queued" {
		t.Fatalf("unexpected output: %#v", output)
	}
}

func TestHTTPAdapterTreatsOKAsSynchronousSuccess(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"result":"done"}`))}, nil
	})}
	output, err := (HTTPAdapter{ProviderKey: "openrouter", Endpoint: "https://provider.example/run", Client: client}).Execute(context.Background(), Input{Payload: []byte(`{}`)})
	if err != nil || output.Status != "succeeded" {
		t.Fatalf("unexpected sync output: %#v, %v", output, err)
	}
}

func TestHTTPAdapterCancelsAsyncRun(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodDelete || !strings.HasSuffix(request.URL.Path, "/run-1") {
			t.Fatalf("unexpected cancel request: %s %s", request.Method, request.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := (HTTPAdapter{ProviderKey: "replicate", Endpoint: "https://provider.example/run", Client: client}).Cancel(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
}
