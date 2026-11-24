package platformruntime

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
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
		if !adminAuthorized(c, false) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"providers": []string{"openrouter", "replicate", "fal.ai"}})
	})
	r.POST("/api/v1/admin/providers/:provider/activate", func(c *gin.Context) {
		if !adminAuthorized(c, true) {
			return
		}
		provider := c.Param("provider")
		if provider != "openrouter" && provider != "replicate" && provider != "fal.ai" {
			c.JSON(http.StatusNotFound, gin.H{"error": "provider_not_found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"active_provider": provider})
	})
	r.GET("/api/v1/admin/capabilities", func(c *gin.Context) {
		if !adminAuthorized(c, false) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"capabilities": []any{}})
	})
	r.POST("/api/v1/admin/credits/adjustments", func(c *gin.Context) {
		if !adminAuthorized(c, true) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "recorded"})
	})
	r.POST("/api/v1/admin/subscriptions/:subscription/reconcile", func(c *gin.Context) {
		if !adminAuthorized(c, true) { return }
		c.JSON(http.StatusAccepted, gin.H{"subscription_id": c.Param("subscription"), "status": "queued"})
	})
}

func adminAuthorized(c *gin.Context, write bool) bool {
	session, err := c.Request.Cookie("saasforge_admin_session")
	secret := strings.TrimSpace(os.Getenv("ADMIN_SESSION_SECRET"))
	if err != nil || !VerifyAdminSession(session.Value, secret, "admin") {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin_auth_required"})
		return false
	}
	if write && c.GetHeader("X-CSRF-Token") == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "csrf_required"})
		return false
	}
	return true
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
