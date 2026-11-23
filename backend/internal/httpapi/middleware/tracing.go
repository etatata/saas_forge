package middleware

import (
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
)

func TracingMiddleware(ports telemetry.Ports) gin.HandlerFunc {
	if ports.Tracer == nil {
		ports.Tracer = telemetry.NoopTracer{}
	}
	return func(c *gin.Context) {
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		ctx, span := ports.Tracer.Start(c.Request.Context(), "http."+route)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		outcome := "ok"
		if v, ok := c.Get("panic_outcome"); ok && v == true {
			outcome = "panic"
		}
		span.End(telemetry.SpanResult{Outcome: outcome})
	}
}
