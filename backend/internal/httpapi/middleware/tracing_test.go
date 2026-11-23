package middleware

import (
	"context"
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

type traceSink struct{ ended []telemetry.SpanResult }
type testSpan struct{ owner *traceSink }

func (s *testSpan) End(r telemetry.SpanResult) { s.owner.ended = append(s.owner.ended, r) }

type testTracer struct{ sink *traceSink }

func (t testTracer) Start(ctx context.Context, _ string) (context.Context, telemetry.Span) {
	return ctx, &testSpan{owner: t.sink}
}
func TestTracingEndsWithPanicOutcome(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &traceSink{}
	r := gin.New()
	r.Use(TracingMiddleware(telemetry.Ports{Tracer: testTracer{sink}}), Recovery())
	r.GET("/panic", func(*gin.Context) { panic("x") })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/panic", nil))
	if len(sink.ended) != 1 || sink.ended[0].Outcome != "panic" {
		t.Fatalf("spans=%+v", sink.ended)
	}
}
