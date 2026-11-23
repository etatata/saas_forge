package middleware

import (
	"crypto/subtle"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
)

func BrowserPolicy(s *identity.Service, domain identity.Domain) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s == nil {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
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
			protocol.PublicError(c, 403, "ORIGIN_REJECTED", "auth.originRejected")
			c.Abort()
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			cookie, err := c.Cookie(identity.CSRFName(domain))
			header := c.GetHeader("X-CSRF-Token")
			if err != nil || subtle.ConstantTimeCompare([]byte(cookie), []byte(header)) != 1 || !s.ValidCSRF(domain, header) {
				protocol.PublicError(c, 403, "CSRF_REJECTED", "auth.csrfRejected")
				c.Abort()
				return
			}
		}
		c.Next()
	}
}
