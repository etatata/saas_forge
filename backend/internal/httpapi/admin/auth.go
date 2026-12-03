package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"saasforge.local/backend/internal/identity"
)

// AuthService is the Admin HTTP surface of the identity service.
type AuthService interface {
	identity.AdminDirectory
	Origin(identity.Domain) string
	CSRFToken(identity.Domain) string
	ValidCSRF(identity.Domain, string) bool
	Login(context.Context, identity.Domain, string, string, string, string) (identity.Session, string, error)
	Authenticate(context.Context, identity.Domain, string) (identity.Session, error)
	Logout(context.Context, identity.Domain, string) error
	Reauthenticate(context.Context, identity.Session, string, string) error
	ReauthenticateAdminMFA(context.Context, identity.Session, string) error
	RequireFresh(context.Context, identity.Session) error
	ChangePassword(context.Context, identity.Session, string, string) error
	RequestEmail(context.Context, identity.Domain, string, string, ...string) error
	ConsumeEmail(context.Context, identity.Domain, string, string, string) error
	StartAdminActivation(context.Context, string) (identity.AdminActivation, error)
	CompleteAdminActivation(context.Context, string, string, string, string) error
}

var _ AuthService = (*identity.Service)(nil)

func adminFailure(c *gin.Context, status int, code, key string) {
	requestID := c.GetString("request_id")
	if requestID == "" {
		requestID = rand.Text()
	}
	c.Header("X-Request-ID", requestID)
	c.AbortWithStatusJSON(status, gin.H{"code": code, "messageKey": key, "params": gin.H{}, "details": []any{}, "requestId": requestID})
}

func authFailure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		adminFailure(c, 401, "UNAUTHENTICATED", "auth.unauthenticated")
	case errors.Is(err, identity.ErrForbidden):
		adminFailure(c, 403, "FORBIDDEN", "auth.forbidden")
	case errors.Is(err, identity.ErrEmailUnverified):
		adminFailure(c, 403, "EMAIL_VERIFICATION_REQUIRED", "auth.emailVerificationRequired")
	case errors.Is(err, identity.ErrReauthentication):
		adminFailure(c, 403, "REAUTHENTICATION_REQUIRED", "auth.reauthenticationRequired")
	case errors.Is(err, identity.ErrInvalid):
		adminFailure(c, 400, "INVALID_INPUT", "request.invalid")
	case errors.Is(err, identity.ErrRateLimited):
		adminFailure(c, 429, "RATE_LIMITED", "request.rateLimited")
	case errors.Is(err, identity.ErrNotFound):
		adminFailure(c, 404, "NOT_FOUND", "resource.notFound")
	case errors.Is(err, identity.ErrConflict):
		adminFailure(c, 409, "CONFLICT", "request.conflict")
	case errors.Is(err, identity.ErrDelivery):
		adminFailure(c, 503, "EMAIL_DELIVERY_UNAVAILABLE", "email.deliveryUnavailable")
	default:
		adminFailure(c, 500, "INTERNAL_ERROR", "request.internalError")
	}
}

func adminRequestAllowed(c *gin.Context, service AuthService, write bool) bool {
	c.Header("Cache-Control", "no-store")
	if service == nil {
		adminFailure(c, 503, "SERVICE_UNAVAILABLE", "auth.unavailable")
		return false
	}
	origin := c.GetHeader("Origin")
	if origin == "" && !write {
		referer, err := url.Parse(c.GetHeader("Referer"))
		if err == nil && referer.Host != "" && referer.User == nil {
			origin = referer.Scheme + "://" + referer.Host
		}
	}
	if origin == "" || origin != service.Origin(identity.Admin) {
		adminFailure(c, 403, "ORIGIN_REJECTED", "origin.rejected")
		return false
	}
	if write {
		token := c.GetHeader("X-CSRF-Token")
		cookie, err := c.Request.Cookie(identity.CSRFName(identity.Admin))
		if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(cookie.Value)) != 1 || !service.ValidCSRF(identity.Admin, token) {
			adminFailure(c, 403, "CSRF_REJECTED", "csrf.rejected")
			return false
		}
	}
	return true
}

func currentAdmin(c *gin.Context, service AuthService) (identity.Session, bool) {
	cookie, err := c.Request.Cookie(identity.CookieName(identity.Admin))
	if err != nil || cookie.Value == "" {
		authFailure(c, identity.ErrUnauthenticated)
		return identity.Session{}, false
	}
	session, err := service.Authenticate(c.Request.Context(), identity.Admin, cookie.Value)
	if err == nil && (session.IdentityDomain != identity.Admin || session.UserID == "") {
		err = identity.ErrUnauthenticated
	}
	if err != nil {
		authFailure(c, err)
		return identity.Session{}, false
	}
	if session.Permissions == nil {
		session.Permissions = []string{}
	}
	return session, true
}

func authorizeAdminSession(c *gin.Context, service AuthService, permission string, write bool) bool {
	return authorizeAdminSessionWithFresh(c, service, permission, write, true)
}

func authorizeAdminSessionWithoutFresh(c *gin.Context, service AuthService, permission string, write bool) bool {
	return authorizeAdminSessionWithFresh(c, service, permission, write, false)
}

func authorizeAdminSessionWithFresh(c *gin.Context, service AuthService, permission string, write, requireFresh bool) bool {
	if !adminRequestAllowed(c, service, write) {
		return false
	}
	session, ok := currentAdmin(c, service)
	if !ok {
		return false
	}
	if permission != "" && !slices.Contains(session.Permissions, permission) {
		authFailure(c, identity.ErrForbidden)
		return false
	}
	if write && requireFresh {
		if err := service.RequireFresh(c.Request.Context(), session); err != nil {
			authFailure(c, err)
			return false
		}
	}
	c.Set("admin_actor_id", session.UserID)
	return true
}

func setAuthCookie(c *gin.Context, name, value string, expires time.Time, secure bool) {
	cookie := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: expires}
	if value == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(c.Writer, cookie)
}

func decodeAuthInput(c *gin.Context, data any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(data) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		authFailure(c, identity.ErrInvalid)
		return false
	}
	return true
}

func completeAuth(c *gin.Context, err error, status int) {
	if err != nil {
		authFailure(c, err)
		return
	}
	c.Status(status)
}

func registerAuth(router *gin.Engine, deps Dependencies) {
	service := deps.Auth
	group := router.Group("/api/v1/admin/auth", func(c *gin.Context) {
		if !adminRequestAllowed(c, service, c.Request.Method != http.MethodGet) {
			return
		}
		c.Next()
	})
	group.GET("/csrf", func(c *gin.Context) {
		token := service.CSRFToken(identity.Admin)
		setAuthCookie(c, identity.CSRFName(identity.Admin), token, time.Now().Add(30*time.Minute), deps.CookieSecure)
		c.JSON(http.StatusOK, gin.H{"csrfToken": token})
	})
	group.POST("/login", func(c *gin.Context) {
		var input struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		session, token, err := service.Login(c.Request.Context(), identity.Admin, input.Email, input.Password, input.Code, c.RemoteIP())
		if err == nil && (session.IdentityDomain != identity.Admin || session.UserID == "" || token == "") {
			err = identity.ErrUnauthenticated
		}
		if err != nil {
			authFailure(c, err)
			return
		}
		if session.Permissions == nil {
			session.Permissions = []string{}
		}
		setAuthCookie(c, identity.CookieName(identity.Admin), token, session.ExpiresAt, deps.CookieSecure)
		c.JSON(http.StatusOK, session)
	})
	group.GET("/session", func(c *gin.Context) {
		if session, ok := currentAdmin(c, service); ok {
			c.JSON(http.StatusOK, session)
		}
	})
	group.POST("/logout", func(c *gin.Context) {
		if _, ok := currentAdmin(c, service); !ok {
			return
		}
		cookie, _ := c.Request.Cookie(identity.CookieName(identity.Admin))
		err := service.Logout(c.Request.Context(), identity.Admin, cookie.Value)
		if err == nil {
			setAuthCookie(c, cookie.Name, "", time.Unix(1, 0), deps.CookieSecure)
		}
		completeAuth(c, err, http.StatusNoContent)
	})
	group.POST("/reauth", func(c *gin.Context) {
		session, ok := currentAdmin(c, service)
		if !ok {
			return
		}
		var input struct {
			Code string `json:"code"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		completeAuth(c, service.ReauthenticateAdminMFA(c.Request.Context(), session, input.Code), http.StatusNoContent)
	})
	group.POST("/password", func(c *gin.Context) {
		session, ok := currentAdmin(c, service)
		if !ok {
			return
		}
		var input struct {
			Current string `json:"currentPassword"`
			New     string `json:"newPassword"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		err := service.ChangePassword(c.Request.Context(), session, input.Current, input.New)
		if err == nil {
			setAuthCookie(c, identity.CookieName(identity.Admin), "", time.Unix(1, 0), deps.CookieSecure)
		}
		completeAuth(c, err, http.StatusNoContent)
	})
	group.POST("/email/request", func(c *gin.Context) {
		var input struct {
			Email   string `json:"email"`
			Purpose string `json:"purpose"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		completeAuth(c, service.RequestEmail(c.Request.Context(), identity.Admin, input.Email, input.Purpose, c.RemoteIP()), http.StatusAccepted)
	})
	group.POST("/email/consume", func(c *gin.Context) {
		var input struct {
			Token    string `json:"token"`
			Purpose  string `json:"purpose"`
			Password string `json:"newPassword"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		completeAuth(c, service.ConsumeEmail(c.Request.Context(), identity.Admin, input.Purpose, input.Token, input.Password), http.StatusNoContent)
	})
	group.POST("/activation/start", func(c *gin.Context) {
		var input struct {
			Token string `json:"token"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		value, err := service.StartAdminActivation(c.Request.Context(), input.Token)
		if err != nil {
			authFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, value)
	})
	group.POST("/activation/complete", func(c *gin.Context) {
		var input struct {
			Token    string `json:"token"`
			Password string `json:"newPassword"`
			Code     string `json:"code"`
		}
		if !decodeAuthInput(c, &input) {
			return
		}
		completeAuth(c, service.CompleteAdminActivation(c.Request.Context(), input.Token, input.Password, input.Code, c.RemoteIP()), http.StatusNoContent)
	})
}
