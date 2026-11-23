package telemetry

import "context"

type SpanResult struct{ Outcome, ErrorCode string }
type Span interface{ End(SpanResult) }
type Tracer interface {
	Start(context.Context, string) (context.Context, Span)
}
type NoopTracer struct{}
type noopSpan struct{}

func (NoopTracer) Start(ctx context.Context, _ string) (context.Context, Span) {
	return ctx, noopSpan{}
}
func (noopSpan) End(SpanResult)      {}
func TraceID(context.Context) string { return "" }
