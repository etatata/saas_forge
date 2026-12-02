package platformruntime

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	adminoverview "saasforge.local/backend/internal/admin/overview"
	adminapi "saasforge.local/backend/internal/httpapi/admin"
	callbackapi "saasforge.local/backend/internal/httpapi/callbacks"
	userapi "saasforge.local/backend/internal/httpapi/user"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func NewRouter(surface string) *gin.Engine {
	return newRouter(surface, nil, &Metrics{}, NewModules())
}

func NewRouterWithMetrics(surface string, metrics *Metrics) *gin.Engine {
	return newRouter(surface, nil, metrics, NewModules())
}

func NewRouterWithRuntime(surface string, runtime *Runtime) *gin.Engine {
	return newRouter(surface, runtime, &Metrics{}, Modules{})
}

func newRouter(surface string, runtime *Runtime, metrics *Metrics, modules Modules) *gin.Engine {
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	if metrics == nil {
		metrics = &Metrics{}
	}
	r.Use(gin.CustomRecoveryWithWriter(nil, reportHTTPPanic(slog.Default())), requestID(), traceID(), accessLog(surface, metrics))
	r.GET("/api/v1/health/live", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "alive", "service": surface})
	})
	r.GET("/api/v1/health/ready", func(c *gin.Context) {
		if runtime == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unready", "service": surface})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		if err := runtime.Ready(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unready", "service": surface})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready", "service": surface})
	})
	if runtime != nil {
		modules = runtime.Modules
	}
	if surface == "user-api" {
		secureCookies := false
		if runtime != nil {
			secureCookies = runtime.Config.EffectiveCookieSecure()
		}
		userDeps := userapi.Dependencies{
			Identity: modules.Identity, Registration: modules.Identity, Sessions: modules.Identity,
			Profile:             modules.Profile,
			InvitedRegistration: invitedRegistrationPort(modules.Identity),
			RegistrationPolicy:  runtimeRegistrationPolicy(runtime),
			TrustedOrigin:       strings.TrimRight(strings.TrimSpace(os.Getenv("USER_ORIGIN")), "/"),
			OAuthState:          modules.Identity,
			OAuth:               modules.OAuth, OAuthAuthorization: modules.OAuthAuthorization,
			Payment: modules.PaymentService, CookieSecure: secureCookies,
		}
		if auth, ok := modules.Identity.(identityusecase.SessionAuthenticator); ok {
			userDeps.SessionAuth = auth
		}
		userDeps.Workspace = modules.Workspace
		userDeps.ProjectFiles = modules.fileService()
		userDeps.Content = modules.PostgresPublicContent
		if surface, ok := modules.UserSubscription.(userapi.SubscriptionSurface); ok {
			userDeps.Subscription = surface
		}
		if modules.UserBilling != nil {
			usage := userCreditUsageAdapter{reader: modules.UserBilling}
			userDeps.Billing = usage
		}
		if modules.UserCredits != nil {
			userDeps.Credits = userCreditUsageAdapter{reader: modules.UserCredits}
		}
		if surface, ok := modules.UserNotifications.(userapi.NotificationSurface); ok {
			userDeps.Notifications = surface
		}
		if surface, ok := modules.UserCatalog.(userapi.CatalogSurface); ok {
			userDeps.Catalog = surface
		}
		if surface, ok := modules.UserAIRuns.(userapi.AIRunSurface); ok {
			userDeps.AIRuns = surface
		}
		if surface, ok := modules.UserFilevault.(userapi.FilevaultSurface); ok {
			userDeps.Filevault = surface
		}
		userapi.Register(r, userDeps)
	}
	if surface == "admin-api" {
		secret := strings.TrimSpace(os.Getenv("ADMIN_SESSION_SECRET"))
		adminDeps := adminapi.Dependencies{
			VerifySession: func(value string) bool { return VerifyAdminSession(value, secret, "admin") },
			ResolveActor:  func(value string) (string, bool) { return AdminSessionActor(value, secret, "admin") },
		}
		stepUpSecret := strings.TrimSpace(os.Getenv("ADMIN_STEP_UP_SECRET"))
		if stepUpSecret != "" {
			adminDeps.StepUp = func(_ string, proof string) bool {
				return subtle.ConstantTimeCompare([]byte(proof), []byte(stepUpSecret)) == 1
			}
		}
		if modules.PostgresAdmin != nil {
			adminDeps.Auditor = modules.PostgresAdmin
			adminDeps.Operations = modules.PostgresAdmin
		}
		if runtime != nil && modules.AdminAuth != nil {
			adminDeps.Auth = modules.AdminAuth
			adminDeps.CookieSecure = runtime.Config.EffectiveCookieSecure()
		}
		adminDeps.PlatformConfig = modules.PlatformConfig
		if checker, ok := modules.Identity.(interface {
			CheckAdminPermission(context.Context, string, string) (bool, error)
		}); ok {
			adminDeps.CheckPermission = func(ctx context.Context, actor, permission string) bool {
				allowed, err := checker.CheckAdminPermission(ctx, actor, permission)
				return err == nil && allowed
			}
		}
		adminDeps.Overview = adminoverview.NewService(func(ctx context.Context, actor, permission string) bool {
			if adminDeps.CheckPermission == nil {
				return false
			}
			return adminDeps.CheckPermission(ctx, actor, permission)
		})
		if surface, ok := modules.Identity.(adminapi.UserAdminSurface); ok {
			adminDeps.UserAdmin = surface
		}
		if surface, ok := modules.Identity.(adminapi.WorkspaceAdminSurface); ok {
			adminDeps.WorkspaceAdmin = surface
		}
		if fresh, ok := modules.Identity.(interface {
			AdminSessionFresh(context.Context, string, string) (bool, error)
		}); ok {
			adminDeps.FreshAdminSession = func(ctx context.Context, token, actor string) bool {
				valid, err := fresh.AdminSessionFresh(ctx, token, actor)
				return err == nil && valid
			}
		}
		adminDeps.Provider = modules.ProviderManager
		adminDeps.Credits = modules.PostgresCredits
		adminDeps.Payment = modules.PaymentService
		adminDeps.Prices = modules.PricePublisher
		adminDeps.Subscription = modules.SubscriptionService
		adminDeps.SubscriptionProvider = modules.SubscriptionProvider
		adminDeps.Content = modules.PostgresContent
		adminapi.Register(r, adminDeps)
	}
	callbackDeps := callbackapi.Dependencies{}
	if runtime != nil {
		callbackDeps.Payment = runtime.Modules.PaymentCallback
		callbackDeps.AI = runtime.Modules.AICallback
	}
	callbackapi.Register(r, callbackDeps)
	return r
}

func invitedRegistrationPort(identity identityusecase.AuthPort) identityusecase.InvitedRegistrationPort {
	if registration, ok := identity.(identityusecase.InvitedRegistrationPort); ok {
		return registration
	}
	return nil
}

func runtimeRegistrationPolicy(runtime *Runtime) string {
	if runtime == nil {
		return "open"
	}
	return runtime.Config.RegistrationPolicy
}

func registerLegacyUserRoutes(r *gin.Engine, modules *Modules) {
	r.POST("/api/v1/auth/register", func(c *gin.Context) {
		var input struct{ Email, Password string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		user, err := modules.Identity.Register(input.Email, input.Password)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": user.ID, "email": user.Email, "status": "created"})
	})
	r.POST("/api/v1/auth/login", func(c *gin.Context) {
		var input struct{ Email, Password string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		session, err := modules.Identity.Login(input.Email, input.Password, time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_credentials"})
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: "saasforge_session", Value: session.ID, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: session.ExpiresAt})
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	r.POST("/api/v1/auth/magic-link", func(c *gin.Context) {
		var input struct{ Email string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		_, _ = modules.Identity.RequestMagicLink(input.Email, time.Now())
		c.JSON(http.StatusAccepted, gin.H{"status": "queued"})
	})
	r.GET("/api/v1/auth/magic-link/consume", func(c *gin.Context) {
		session, err := modules.Identity.ConsumeMagicLink(c.Query("token"), time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "magic_link_rejected"})
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: "saasforge_session", Value: session.ID, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: session.ExpiresAt})
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	r.GET("/api/v1/auth/oauth/:provider/start", func(c *gin.Context) {
		state, err := modules.Identity.BeginOAuth(c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), time.Now())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"state": state, "provider": c.Param("provider")})
	})
	r.GET("/api/v1/auth/oauth/:provider/callback", func(c *gin.Context) {
		if modules.OAuth == nil || c.Query("code") == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_provider_unavailable"})
			return
		}
		identity, err := modules.OAuth.Exchange(c.Request.Context(), c.Param("provider"), c.Query("code"), c.Query("redirect_uri"), c.Query("code_verifier"))
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_code_exchange_rejected"})
			return
		}
		completer, ok := modules.Identity.(identityusecase.OAuthCompletionPort)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_completion_unavailable"})
			return
		}
		session, err := completer.CompleteOAuthIdentity(c.Query("state"), c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), identity.Subject, identity.Email, time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_callback_rejected"})
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: "saasforge_session", Value: session.ID, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: session.ExpiresAt})
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	r.GET("/api/v1/me", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"authenticated": false})
	})
	r.POST("/api/v1/ai/runs", func(c *gin.Context) {
		c.JSON(http.StatusGone, gin.H{"code": "LEGACY_ENDPOINT", "messageKey": "migration.endpointRemoved", "params": map[string]any{}, "details": []any{}})
	})
	r.GET("/api/v1/subscriptions", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"subscriptions": []any{}})
	})
	r.GET("/api/v1/credits", func(c *gin.Context) {
		c.JSON(http.StatusGone, gin.H{"code": "LEGACY_ENDPOINT", "messageKey": "migration.endpointRemoved", "params": map[string]any{}, "details": []any{}})
	})
}

func registerLegacyAdminRoutes(r *gin.Engine) {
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
		if !adminAuthorized(c, true) {
			return
		}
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
	csrfCookie, cookieErr := c.Request.Cookie("saasforge_csrf")
	if write && (cookieErr != nil || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-CSRF-Token")), []byte(csrfCookie.Value)) != 1) {
		c.JSON(http.StatusForbidden, gin.H{"error": "csrf_invalid"})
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

func reportHTTPPanic(logger *slog.Logger) gin.RecoveryFunc {
	return func(c *gin.Context, _ any) {
		logger.ErrorContext(c.Request.Context(), "http handler panic", "request_id", c.GetString("request_id"), "route", c.FullPath())
		c.AbortWithStatus(http.StatusInternalServerError)
	}
}
