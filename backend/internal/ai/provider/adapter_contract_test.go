package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestAdaptersExposeExecutionLifecycleAndUsagePorts(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(nilBody{})}, nil
	})}
	var adapter Adapter = OpenRouterHTTP("https://provider.example/run", "secret", client)

	if _, err := adapter.Submit(context.Background(), Input{Capability: "text-generation", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Query(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.GetResult(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.NormalizeUsage([]byte(`{"input_tokens":1,"output_tokens":2}`)); err != nil {
		t.Fatal(err)
	}
	if got := adapter.ClassifyError(errors.New("temporary provider failure")); got == "" {
		t.Fatal("adapter did not classify provider error")
	}
}

type nilBody struct{}

func (nilBody) Read([]byte) (int, error) { return 0, io.EOF }
func (nilBody) Close() error             { return nil }
