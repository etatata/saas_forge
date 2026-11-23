package middleware

import (
	"context"
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

func MetricsMiddleware(ports telemetry.Ports) gin.HandlerFunc {
	if ports.Metrics == nil {
		ports.Metrics = telemetry.NoopMetrics{}
	}
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		outcome := "ok"
		if v, ok := c.Get("panic_outcome"); ok && v == true {
			outcome = "panic"
		}
		errorCode, _ := c.Get("error_code")
		code, _ := errorCode.(string)
		if code == "" {
			code = "none"
		}
		labels := map[string]string{"method": c.Request.Method, "route": route, "status": strconv.Itoa(c.Writer.Status()), "error_code": code, "outcome": outcome}
		ports.Metrics.Observe(context.Background(), telemetry.Metric{Name: "http_requests_total", Value: 1, Labels: labels})
		ports.Metrics.Observe(context.Background(), telemetry.Metric{Name: "http_request_duration_seconds", Value: time.Since(started).Seconds(), Labels: labels})
	}
}
