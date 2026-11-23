package protocol

import (
	"crypto/subtle"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/url"
)

func CurrentSession(c *gin.Context, s *identity.Service, domain identity.Domain) (identity.Session, bool) {
	token, err := c.Cookie(identity.CookieName(domain))
	if err != nil {
		IdentityError(c, identity.ErrUnauthenticated)
		return identity.Session{}, false
	}
	session, err := s.Authenticate(c.Request.Context(), domain, token)
	if err != nil {
		IdentityError(c, err)
		return identity.Session{}, false
	}
	return session, true
}
func Decode(c *gin.Context, target any) bool {
	return DecodeLimited(c, target, 16<<10)
}
func DecodeLimited(c *gin.Context, target any, limit int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		PublicError(c, 400, "INVALID_INPUT", "input.invalid")
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		PublicError(c, 400, "INVALID_INPUT", "input.invalid")
		return false
	}
	return true
}
func IdentityError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		PublicError(c, 401, "UNAUTHENTICATED", "auth.invalidCredentials")
	case errors.Is(err, identity.ErrReauthentication):
		PublicError(c, 403, "REAUTHENTICATION_REQUIRED", "auth.reauthenticationRequired")
	case errors.Is(err, identity.ErrEmailUnverified):
		PublicError(c, 403, "EMAIL_VERIFICATION_REQUIRED", "auth.emailVerificationRequired")
	case errors.Is(err, identity.ErrNotFound):
		PublicError(c, 404, "NOT_FOUND", "resource.notFound")
	case errors.Is(err, identity.ErrLastOwner):
		PublicError(c, 409, "LAST_OWNER_REQUIRED", "workspace.lastOwnerRequired")
	case errors.Is(err, identity.ErrLastAdminManager):
		PublicError(c, 409, "LAST_ADMIN_MANAGER_REQUIRED", "admin.lastManagerRequired")
	case errors.Is(err, identity.ErrSelfChange):
		PublicError(c, 403, "ADMIN_SELF_CHANGE_FORBIDDEN", "admin.selfChangeForbidden")
	case errors.Is(err, identity.ErrWorkspaceRestricted):
		PublicError(c, 403, "WORKSPACE_RESTRICTED", "workspace.restricted")
	case errors.Is(err, identity.ErrConflict):
		PublicError(c, 409, "CONFLICT", "resource.conflict")
	case errors.Is(err, identity.ErrForbidden):
		PublicError(c, 403, "FORBIDDEN", "auth.forbidden")
	case errors.Is(err, identity.ErrRateLimited):
		c.Header("Retry-After", "900")
		PublicError(c, 429, "RATE_LIMITED", "auth.rateLimited")
	case errors.Is(err, identity.ErrInvalid):
		PublicError(c, 400, "INVALID_INPUT", "input.invalid")
	case errors.Is(err, identity.ErrAvatarUnavailable):
		PublicError(c, 503, "PROFILE_AVATAR_UNAVAILABLE", "profile.avatarUnavailable")
	case errors.Is(err, identity.ErrDelivery):
		PublicError(c, 503, "EMAIL_DELIVERY_UNAVAILABLE", "auth.emailDeliveryUnavailable")
	default:
		PublicError(c, 500, "INTERNAL_ERROR", "service.internalError")
	}
}

func IdentitySite(s *identity.Service, domain identity.Domain) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s == nil {
			PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			c.Abort()
			return
		}
		origin := c.GetHeader("Origin")
		if origin == "" {
			if referer, err := url.Parse(c.GetHeader("Referer")); err == nil && referer.Host != "" {
				origin = referer.Scheme + "://" + referer.Host
			}
		}
		if origin != s.Origin(domain) {
			PublicError(c, 403, "ORIGIN_REJECTED", "auth.originRejected")
			c.Abort()
			return
		}
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			cookie, err := c.Cookie(identity.CSRFName(domain))
			header := c.GetHeader("X-CSRF-Token")
			if err != nil || subtle.ConstantTimeCompare([]byte(cookie), []byte(header)) != 1 || !s.ValidCSRF(domain, header) {
				PublicError(c, 403, "CSRF_REJECTED", "auth.csrfRejected")
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

func PublicError(c *gin.Context, status int, code, key string) {
	SetErrorCode(c, code)
	c.JSON(status, gin.H{"code": code, "messageKey": key, "params": gin.H{}, "details": []any{}, "requestId": c.GetString("request_id")})
}

// SetErrorCode exposes the stable public code to the assembled observation chain.
func SetErrorCode(c *gin.Context, code string) { c.Set("error_code", code) }

func CatalogError(c *gin.Context, err error) {
	var blocked *catalog.PublishBlockedError
	var margin *catalog.MarginBlockedError
	switch {
	case errors.As(err, &margin):
		SetErrorCode(c, "CATALOG_MARGIN_BLOCKED")
		c.JSON(422, gin.H{"code": "CATALOG_MARGIN_BLOCKED", "messageKey": "catalog.marginBlocked", "params": gin.H{}, "details": margin, "requestId": c.GetString("request_id")})
	case errors.Is(err, catalog.ErrCostUnverified):
		PublicError(c, 422, "CATALOG_COST_UNVERIFIED", "catalog.costUnverified")
	case errors.As(err, &blocked):
		SetErrorCode(c, "CATALOG_PUBLISH_BLOCKED")
		c.JSON(422, gin.H{"code": "CATALOG_PUBLISH_BLOCKED", "messageKey": "catalog.publishBlocked", "params": gin.H{}, "details": blocked.Missing, "requestId": c.GetString("request_id")})
	case errors.Is(err, catalog.ErrCodeTaken):
		PublicError(c, 409, "CATALOG_CODE_TAKEN", "catalog.codeTaken")
	case errors.Is(err, catalog.ErrUnavailable):
		PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
	default:
		IdentityError(c, err)
	}
}
