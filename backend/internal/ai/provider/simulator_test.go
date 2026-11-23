package provider

import (
	"context"
	"errors"
	"testing"
)

func TestSimulatorCoversSuccessAndRetryableFailure(t *testing.T) {
	simulator := NewSimulator()
	output, err := simulator.Execute(context.Background(), Input{Capability: "text-generation", Payload: []byte("ok")})
	if err != nil || output.Status != "succeeded" {
		t.Fatalf("unexpected success: %#v, %v", output, err)
	}
	simulator.Errors["video-generation"] = errors.New("provider unavailable")
	output, err = simulator.Execute(context.Background(), Input{Capability: "video-generation"})
	if err == nil || !output.RetryableError {
		t.Fatalf("expected retryable failure: %#v, %v", output, err)
	}
}
