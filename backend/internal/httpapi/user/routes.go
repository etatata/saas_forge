package user

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

type Dependencies struct {
	Identity     identityusecase.AuthPort
	OAuth        identityusecase.OAuthExchangePort
	CookieSecure bool
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	Register(router, deps)
	return router
}

func Register(router *gin.Engine, deps Dependencies) {
	router.POST("/api/v1/auth/register", func(c *gin.Context) {
		if deps.Identity == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		var input struct{ Email, Password string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		user, err := deps.Identity.Register(input.Email, input.Password)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": user.ID, "email": user.Email, "status": "created"})
	})
	router.POST("/api/v1/auth/login", func(c *gin.Context) {
		if deps.Identity == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		var input struct{ Email, Password string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		session, err := deps.Identity.Login(input.Email, input.Password, time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_credentials"})
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	router.POST("/api/v1/auth/magic-link", func(c *gin.Context) {
		if deps.Identity == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		var input struct{ Email string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		_, _ = deps.Identity.RequestMagicLink(input.Email, time.Now())
		c.JSON(http.StatusAccepted, gin.H{"status": "queued"})
	})
	router.GET("/api/v1/auth/magic-link/consume", func(c *gin.Context) {
		if deps.Identity == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		session, err := deps.Identity.ConsumeMagicLink(c.Query("token"), time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "magic_link_rejected"})
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	router.GET("/api/v1/auth/oauth/:provider/start", func(c *gin.Context) {
		if deps.Identity == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		state, err := deps.Identity.BeginOAuth(c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), time.Now())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"state": state, "provider": c.Param("provider")})
	})
	router.GET("/api/v1/auth/oauth/:provider/callback", func(c *gin.Context) {
		if deps.Identity == nil || deps.OAuth == nil || c.Query("code") == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_provider_unavailable"})
			return
		}
		identity, err := deps.OAuth.Exchange(c.Request.Context(), c.Param("provider"), c.Query("code"), c.Query("redirect_uri"), c.Query("code_verifier"))
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_code_exchange_rejected"})
			return
		}
		completer, ok := deps.Identity.(identityusecase.OAuthCompletionPort)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_completion_unavailable"})
			return
		}
		session, err := completer.CompleteOAuthIdentity(c.Query("state"), c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), identity.Subject, identity.Email, time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_callback_rejected"})
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	router.GET("/api/v1/me", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"authenticated": false}) })
	router.POST("/api/v1/ai/runs", func(c *gin.Context) { c.JSON(http.StatusAccepted, gin.H{"status": "queued", "run_id": "pending"}) })
	router.GET("/api/v1/subscriptions", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"subscriptions": []any{}}) })
	router.GET("/api/v1/credits", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"balance": 0, "ledger": []any{}}) })
}

func setSessionCookie(c *gin.Context, name, value string, expires time.Time, secure bool) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: expires})
}
