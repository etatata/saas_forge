package middleware

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func RequireSession(s *identity.Service, domain identity.Domain, key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s == nil {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			c.Abort()
			return
		}
		token, err := c.Cookie(identity.CookieName(domain))
		if err != nil {
			protocol.IdentityError(c, identity.ErrUnauthenticated)
			c.Abort()
			return
		}
		session, err := s.Authenticate(c.Request.Context(), domain, token)
		if err != nil {
			protocol.IdentityError(c, err)
			c.Abort()
			return
		}
		c.Set(key, session)
		c.Next()
	}
}

func SessionFrom(c *gin.Context, key string) identity.Session {
	return c.MustGet(key).(identity.Session)
}
