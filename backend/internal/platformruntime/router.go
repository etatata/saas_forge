package platformruntime

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
)

func NewRouter(surface string) *gin.Engine {
	return NewRouterWithMetrics(surface, &Metrics{})
}

func NewRouterWithMetrics(surface string, metrics *Metrics) *gin.Engine {
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	if metrics == nil {
		metrics = &Metrics{}
	}
	r.Use(gin.Recovery(), requestID(), traceID(), accessLog(surface, metrics))
	r.GET("/api/v1/health/live", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "alive", "service": surface})
	})
	r.GET("/api/v1/health/ready", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ready", "service": surface})
	})
	if surface == "user-api" {
		registerUserRoutes(r)
	}
	if surface == "admin-api" {
		registerAdminRoutes(r)
	}
	registerCallbacks(r)
	return r
}

func registerUserRoutes(r *gin.Engine) {
	r.POST("/api/v1/auth/register", func(c *gin.Context) {
		c.JSON(http.StatusCreated, gin.H{"status": "created"})
	})
	r.POST("/api/v1/auth/login", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	r.POST("/api/v1/auth/magic-link", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"status": "queued"})
	})
	r.GET("/api/v1/me", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"authenticated": false})
	})
	r.POST("/api/v1/ai/runs", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"status": "queued", "run_id": "pending"})
	})
	r.GET("/api/v1/subscriptions", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"subscriptions": []any{}})
	})
	r.GET("/api/v1/credits", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"balance": 0, "ledger": []any{}})
	})
}

func registerAdminRoutes(r *gin.Engine) {
	r.GET("/api/v1/admin/providers", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"providers": []string{"openrouter", "replicate", "fal.ai"}})
	})
	r.GET("/api/v1/admin/capabilities", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"capabilities": []any{}})
	})
	r.POST("/api/v1/admin/credits/adjustments", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"status": "recorded"})
	})
}

func registerCallbacks(r *gin.Engine) {
	r.POST("/api/v1/callbacks/stripe", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"status": "accepted"})
	})
	r.POST("/api/v1/callbacks/ai/:provider", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"status": "accepted", "provider": c.Param("provider")})
	})
}

func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if requestID == "" {
			requestID = time.Now().UTC().Format("20060102150405.000000000")
		}
		c.Header("X-Request-ID", requestID)
		c.Set("request_id", requestID)
		c.Next()
	}
}

func traceID() gin.HandlerFunc {
	return func(c *gin.Context) {
		traceID := c.GetHeader("X-Trace-ID")
		if traceID == "" {
			traceID = c.GetString("request_id")
		}
		c.Header("X-Trace-ID", traceID)
		c.Set("trace_id", traceID)
		c.Next()
	}
}

func accessLog(surface string, metrics *Metrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		metrics.ObserveRequest()
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Info("http_request", "service", surface, "request_id", c.GetString("request_id"), "trace_id", c.GetString("trace_id"), "method", c.Request.Method, "path", c.Request.URL.Path, "status", c.Writer.Status(), "duration_ms", time.Since(started).Milliseconds())
	}
}
