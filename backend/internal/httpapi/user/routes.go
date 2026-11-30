package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	fileusecase "saasforge.local/backend/internal/filevault/usecase"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
)

type PaymentCreator interface {
	CreateOrder(context.Context, paymentusecase.OrderInput) (paymentusecase.OrderRecord, error)
}

type Dependencies struct {
	ProjectFiles *fileusecase.ProjectService
	// Identity is kept as an aggregate compatibility capability. New callers
	// should provide the narrow ports below so each route receives only the
	// identity behavior it orchestrates.
	Identity            identityusecase.AuthPort
	Registration        identityusecase.RegistrationPort
	InvitedRegistration identityusecase.InvitedRegistrationPort
	Sessions            identityusecase.SessionPort
	SessionAuth         identityusecase.SessionAuthenticator
	Security            identityusecase.SecurityPort
	Email               identityusecase.EmailPort
	Profile             identityusecase.ProfilePort
	RegistrationPolicy  string
	TrustedOrigin       string
	Workspace           WorkspaceSurface
	OAuthState          identityusecase.OAuthStatePort
	OAuthCompletion     identityusecase.OAuthCompletionPort
	OAuth               identityusecase.OAuthExchangePort
	OAuthAuthorization  map[string]identityusecase.OAuthAuthorizationPort
	Payment             PaymentCreator
	CookieSecure        bool
	SiteDesign          SiteDesignReader
	Notifications       NotificationSurface
	Billing             BillingUsageSurface
	Credits             CreditsSurface
	Subscription        SubscriptionSurface
	Catalog             CatalogSurface
	AIRuns              AIRunSurface
	Filevault           FilevaultSurface
	Content             ContentPublicSurface
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	Register(router, deps)
	return router
}

func Register(router *gin.Engine, deps Dependencies) {
	if strings.TrimSpace(deps.TrustedOrigin) != "" {
		router.Use(func(c *gin.Context) {
			c.Set("user_trusted_origin", deps.TrustedOrigin)
			c.Next()
		})
	}
	registerWorkspaceRoutes(router, deps)
	registerProjectFiles(router, deps)
	registerProfileRoutes(router, deps)
	registerSurfaceRoutes(router, deps)
	registerPublicContentRoutes(router, deps)
	router.POST("/api/v1/auth/register", func(c *gin.Context) {
		if deps.registrationPort() == nil && deps.invitedRegistrationPort() == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		var input struct {
			Email, Password, Token string
		}
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if input.Token != "" {
			registration := deps.invitedRegistrationPort()
			if registration == nil {
				writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
				return
			}
			key := c.GetHeader("Idempotency-Key")
			if key == "" || !requireCSRF(c) {
				if key == "" {
					writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
				}
				return
			}
			result, err := registration.RegisterInvited(input.Email, input.Password, input.Token, key, c.ClientIP())
			if err != nil {
				writeAuthError(c, err)
				return
			}
			noStore(c)
			c.JSON(http.StatusCreated, result)
			return
		}
		key := c.GetHeader("Idempotency-Key")
		if key == "" {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if !requireCSRF(c) {
			return
		}
		if deps.registrationPolicy() == "invite" {
			writeAPIError(c, http.StatusBadRequest, "REGISTRATION_INVITE_REQUIRED", "registration.inviteRequired")
			return
		}
		registration := deps.registrationPort()
		if registration == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		keyed, ok := registration.(identityusecase.RegistrationWithKeyPort)
		if !ok {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		user, err := keyed.RegisterWithKey(input.Email, input.Password, key, c.ClientIP())
		if err != nil {
			writeAuthError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusCreated, gin.H{"id": user.ID, "email": user.Email, "status": "created"})
	})
	router.POST("/api/v1/auth/login", func(c *gin.Context) {
		sessions := deps.sessionPort()
		if sessions == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		var input struct{ Email, Password string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		session, err := sessions.Login(input.Email, input.Password, time.Now())
		if err != nil {
			writeAuthError(c, err)
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		noStore(c)
		c.JSON(http.StatusOK, gin.H{"userId": session.UserID, "identityDomain": "user", "email": input.Email, "permissions": []string{}, "expiresAt": session.ExpiresAt, "reauthenticatedAt": nil})
	})
	router.POST("/api/v1/auth/magic-link", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		registration := deps.registrationPort()
		if registration == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		var input struct{ Email string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		_, _ = registration.RequestMagicLink(input.Email, time.Now())
		c.JSON(http.StatusAccepted, gin.H{"status": "queued"})
	})
	router.POST("/api/v1/auth/logout", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		security := deps.securityPort()
		if security == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		cookie, err := c.Request.Cookie("saasforge_session")
		if err != nil || cookie.Value == "" {
			writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
			return
		}
		if _, ok := userSession(c, deps); !ok {
			return
		}
		if err := security.Logout(cookie.Value); err != nil {
			writeAuthError(c, err)
			return
		}
		clearSessionCookie(c, "saasforge_session", deps.CookieSecure)
		noStore(c)
		c.Status(http.StatusNoContent)
	})
	router.POST("/api/v1/auth/reauth", func(c *gin.Context) {
		handleSecurityMutation(c, deps, func(security identityusecase.SecurityPort, token, password string) error {
			return security.Reauthenticate(token, password, time.Now())
		})
	})
	router.POST("/api/v1/auth/password", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		security := deps.securityPort()
		if security == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		cookie, err := c.Request.Cookie("saasforge_session")
		if err != nil || cookie.Value == "" {
			writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
			return
		}
		if _, ok := userSession(c, deps); !ok {
			return
		}
		var input struct{ CurrentPassword, NewPassword string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if err := security.ChangePassword(cookie.Value, input.CurrentPassword, input.NewPassword, time.Now()); err != nil {
			writeAuthError(c, err)
			return
		}
		clearSessionCookie(c, "saasforge_session", deps.CookieSecure)
		noStore(c)
		c.Status(http.StatusNoContent)
	})
	router.POST("/api/v1/auth/email/request", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		emailPort := deps.emailPort()
		if emailPort == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		var input struct{ Email, Purpose string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil || (input.Purpose != "verify_email" && input.Purpose != "reset_password") {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if err := emailPort.RequestEmail(input.Email, input.Purpose, time.Now()); err != nil && !errors.Is(err, identityusecase.ErrInvalidCredentials) {
			writeAuthError(c, err)
			return
		}
		noStore(c)
		c.Status(http.StatusAccepted)
	})
	router.POST("/api/v1/auth/email/consume", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		emailPort := deps.emailPort()
		if emailPort == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
			return
		}
		var input struct{ Token, Purpose, NewPassword string }
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil || (input.Purpose != "verify_email" && input.Purpose != "reset_password") || input.Token == "" {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if err := emailPort.ConsumeEmail(input.Token, input.Purpose, input.NewPassword, time.Now()); err != nil {
			writeAuthError(c, err)
			return
		}
		noStore(c)
		c.Status(http.StatusNoContent)
	})
	router.GET("/api/v1/auth/magic-link/consume", func(c *gin.Context) {
		sessions := deps.sessionPort()
		if sessions == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		session, err := sessions.ConsumeMagicLink(c.Query("token"), time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "magic_link_rejected"})
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	router.GET("/api/v1/auth/oauth/:provider/start", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		oauthState := deps.oauthStatePort()
		if oauthState == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "identity_unavailable"})
			return
		}
		state, err := oauthState.BeginOAuth(c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), time.Now())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		response := gin.H{"state": state, "provider": c.Param("provider")}
		if provider := deps.OAuthAuthorization[c.Param("provider")]; provider != nil {
			target, err := provider.URL(c.Query("redirect_uri"), c.Query("code_verifier"), state)
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_provider_unavailable"})
				return
			}
			response["authorizationUrl"] = target
		}
		c.JSON(http.StatusOK, response)
	})
	router.GET("/api/v1/auth/oauth/:provider/callback", func(c *gin.Context) {
		completion := deps.oauthCompletionPort()
		if completion == nil || deps.OAuth == nil || c.Query("code") == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "oauth_provider_unavailable"})
			return
		}
		identity, err := deps.OAuth.Exchange(c.Request.Context(), c.Param("provider"), c.Query("code"), c.Query("redirect_uri"), c.Query("code_verifier"))
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_code_exchange_rejected"})
			return
		}
		session, err := completion.CompleteOAuthIdentity(c.Query("state"), c.Param("provider"), c.Query("redirect_uri"), c.Query("code_verifier"), identity.Subject, identity.Email, time.Now())
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "oauth_callback_rejected"})
			return
		}
		setSessionCookie(c, "saasforge_session", session.ID, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"status": "authenticated"})
	})
	router.GET("/api/v1/me", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"authenticated": false}) })
	router.GET("/api/v1/site-design", func(c *gin.Context) {
		locale := c.Query("locale")
		if locale == "" {
			locale = "zh-CN"
		}
		if locale != "zh-CN" && locale != "en-US" {
			locale = "zh-CN"
		}
		request := PublicSiteDesignRequest{Environment: "development", ScopeType: "global", ScopeID: "global", Locale: locale}
		if deps.SiteDesign != nil {
			value, ok, err := deps.SiteDesign.ReadPublished(c.Request.Context(), request)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "site_design_unavailable"})
				return
			}
			if ok {
				c.JSON(http.StatusOK, gin.H{"locale": value.Locale, "theme_key": value.ThemeKey, "template_key": value.TemplateKey, "version": value.Version})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"locale": locale, "theme_key": "saasforge-default", "template_key": "default", "version": 1})
	})
	router.POST("/api/v1/checkout", func(c *gin.Context) {
		if deps.Payment == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "payment_unavailable"})
			return
		}
		var input paymentusecase.OrderInput
		if err := c.ShouldBindJSON(&input); err != nil || input.IdempotencyKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_checkout"})
			return
		}
		order, err := deps.Payment.CreateOrder(c.Request.Context(), input)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "checkout_failed"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"order_id": order.ID, "status": order.Status})
	})
	router.POST("/api/v1/ai/runs", func(c *gin.Context) {
		writeAPIError(c, http.StatusGone, "LEGACY_ENDPOINT", "migration.endpointRemoved")
	})
	router.GET("/api/v1/subscriptions", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"subscriptions": []any{}}) })
	router.GET("/api/v1/credits", func(c *gin.Context) {
		writeAPIError(c, http.StatusGone, "LEGACY_ENDPOINT", "migration.endpointRemoved")
	})
}

func (d Dependencies) registrationPort() identityusecase.RegistrationPort {
	if d.Registration != nil {
		return d.Registration
	}
	return d.Identity
}

func (d Dependencies) registrationPolicy() string {
	if d.RegistrationPolicy == "invite" {
		return "invite"
	}
	return "open"
}

func (d Dependencies) invitedRegistrationPort() identityusecase.InvitedRegistrationPort {
	if d.InvitedRegistration != nil {
		return d.InvitedRegistration
	}
	if port, ok := d.Identity.(identityusecase.InvitedRegistrationPort); ok {
		return port
	}
	return nil
}

func (d Dependencies) securityPort() identityusecase.SecurityPort {
	if d.Security != nil {
		return d.Security
	}
	if port, ok := d.Identity.(identityusecase.SecurityPort); ok {
		return port
	}
	return nil
}

func (d Dependencies) emailPort() identityusecase.EmailPort {
	if d.Email != nil {
		return d.Email
	}
	if port, ok := d.Identity.(identityusecase.EmailPort); ok {
		return port
	}
	return nil
}

func (d Dependencies) sessionPort() identityusecase.SessionPort {
	if d.Sessions != nil {
		return d.Sessions
	}
	return d.Identity
}

func (d Dependencies) oauthStatePort() identityusecase.OAuthStatePort {
	if d.OAuthState != nil {
		return d.OAuthState
	}
	return d.Identity
}

func (d Dependencies) oauthCompletionPort() identityusecase.OAuthCompletionPort {
	if d.OAuthCompletion != nil {
		return d.OAuthCompletion
	}
	if completion, ok := d.Identity.(identityusecase.OAuthCompletionPort); ok {
		return completion
	}
	return nil
}

func setSessionCookie(c *gin.Context, name, value string, expires time.Time, secure bool) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: expires})
}

func clearSessionCookie(c *gin.Context, name string, secure bool) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: "", Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0)})
}

func handleSecurityMutation(c *gin.Context, deps Dependencies, action func(identityusecase.SecurityPort, string, string) error) {
	if !requireCSRF(c) {
		return
	}
	security := deps.securityPort()
	if security == nil {
		writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
		return
	}
	cookie, err := c.Request.Cookie("saasforge_session")
	if err != nil || cookie.Value == "" {
		writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
		return
	}
	if _, ok := userSession(c, deps); !ok {
		return
	}
	var input struct{ Password string }
	if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil || input.Password == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
		return
	}
	if err := action(security, cookie.Value, input.Password); err != nil {
		writeAuthError(c, err)
		return
	}
	noStore(c)
	c.Status(http.StatusNoContent)
}

func writeAuthError(c *gin.Context, err error) {
	status, code, messageKey := http.StatusBadRequest, "INVALID_REQUEST", "request.invalid"
	switch {
	case errors.Is(err, identityusecase.ErrConflict):
		status, code, messageKey = http.StatusConflict, "CONFLICT", "request.conflict"
	case errors.Is(err, identityusecase.ErrEmailVerificationRequired):
		status, code, messageKey = http.StatusForbidden, "EMAIL_VERIFICATION_REQUIRED", "auth.emailVerificationRequired"
	case errors.Is(err, identityusecase.ErrInvalidCredentials), errors.Is(err, identityusecase.ErrTokenConsumed), errors.Is(err, identityusecase.ErrTokenExpired):
		status, code, messageKey = http.StatusUnauthorized, "UNAUTHENTICATED", "auth.required"
	}
	writeAPIError(c, status, code, messageKey)
}
