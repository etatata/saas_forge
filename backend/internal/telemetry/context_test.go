package telemetry

import (
	"context"
	"testing"
)

func TestContextRoundTripIsolated(t *testing.T) {
	ctx := WithRequest(context.Background(), Request{Service: "merchant", RequestID: "r1", Method: "GET", Route: "/ok"})
	r, ok := RequestFrom(ctx)
	if !ok || r.RequestID != "r1" {
		t.Fatalf("request=%+v ok=%v", r, ok)
	}
	if _, ok := RequestFrom(context.Background()); ok {
		t.Fatal("request leaked to empty context")
	}
}
