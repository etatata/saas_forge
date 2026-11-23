package middleware

import (
	"context"
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
	"io"
	"time"
)

func AccessLog(ports telemetry.Ports) gin.HandlerFunc {
	if ports.Logger == nil {
		ports.Logger = telemetry.NewSlogLogger(io.Discard)
	}
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		outcome := "ok"
		if value, exists := c.Get("panic_outcome"); exists && value == true {
			outcome = "panic"
		}
		errorCode, _ := c.Get("error_code")
		code, _ := errorCode.(string)
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		ports.Logger.Log(context.Background(), telemetry.RequestLog{RequestID: c.GetString("request_id"), Method: c.Request.Method, Route: route, Status: c.Writer.Status(), ErrorCode: code, DurationMS: time.Since(started).Milliseconds(), Outcome: outcome})
	}
}
