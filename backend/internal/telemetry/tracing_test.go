package telemetry

import (
	"context"
	"testing"
)

func TestNoopTracerHasAbsentTrace(t *testing.T) {
	ctx, span := NoopTracer{}.Start(context.Background(), "http.request")
	if TraceID(ctx) != "" {
		t.Fatal("noop trace id invented")
	}
	span.End(SpanResult{Outcome: "ok"})
}
