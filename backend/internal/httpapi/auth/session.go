package auth

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"net/http"
	"time"
)

func Register(r *gin.Engine, s *identity.Service, domain identity.Domain, extend func(*gin.RouterGroup)) {
	prefix := "/api/v1/auth"
	if domain == identity.Admin {
		prefix = "/api/v1/admin/auth"
	}
	{
		g := r.Group(prefix)
		g.Use(protocol.IdentitySite(s, domain))
		g.GET("/csrf", func(c *gin.Context) {
			token, err := c.Cookie(identity.CSRFName(domain))
			if err != nil || !s.ValidCSRF(domain, token) {
				token = s.CSRFToken(domain)
			}
			http.SetCookie(c.Writer, &http.Cookie{Name: identity.CSRFName(domain), Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 1800})
			c.JSON(200, gin.H{"csrfToken": token})
		})
		extend(g)
		g.POST("/login", func(c *gin.Context) {
			var input struct {
				Email    string `json:"email"`
				Password string `json:"password"`
				Code     string `json:"code,omitempty"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			session, token, err := s.Login(c.Request.Context(), domain, input.Email, input.Password, input.Code, c.ClientIP())
			if err != nil {
				protocol.IdentityError(c, err)
				return
			}
			http.SetCookie(c.Writer, &http.Cookie{Name: identity.CookieName(domain), Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: session.ExpiresAt.UTC(), MaxAge: int((12 * time.Hour).Seconds())})
			c.JSON(200, session)
		})
		g.GET("/session", func(c *gin.Context) {
			session, ok := protocol.CurrentSession(c, s, domain)
			if ok {
				c.JSON(200, session)
			}
		})
		g.POST("/logout", func(c *gin.Context) {
			token, _ := c.Cookie(identity.CookieName(domain))
			if err := s.Logout(c.Request.Context(), domain, token); err != nil {
				protocol.IdentityError(c, err)
				return
			}
			http.SetCookie(c.Writer, &http.Cookie{Name: identity.CookieName(domain), Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
			c.Status(204)
		})
		g.POST("/reauth", func(c *gin.Context) {
			session, ok := protocol.CurrentSession(c, s, domain)
			if !ok {
				return
			}
			var input struct {
				Password string `json:"password"`
				Code     string `json:"code,omitempty"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			if err := s.Reauthenticate(c.Request.Context(), session, input.Password, input.Code); err != nil {
				protocol.IdentityError(c, err)
				return
			}
			c.Status(204)
		})
		g.POST("/email/request", func(c *gin.Context) {
			var input struct {
				Email   string `json:"email"`
				Purpose string `json:"purpose"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			if err := s.RequestEmail(c.Request.Context(), domain, input.Email, input.Purpose, c.ClientIP()); err != nil {
				protocol.IdentityError(c, err)
				return
			}
			c.Status(202)
		})
		g.POST("/email/consume", func(c *gin.Context) {
			var input struct {
				Token    string `json:"token"`
				Purpose  string `json:"purpose"`
				Password string `json:"newPassword,omitempty"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			if err := s.ConsumeEmail(c.Request.Context(), domain, input.Purpose, input.Token, input.Password); err != nil {
				protocol.IdentityError(c, err)
				return
			}
			c.Status(204)
		})
		g.POST("/password", func(c *gin.Context) {
			session, ok := protocol.CurrentSession(c, s, domain)
			if !ok {
				return
			}
			var input struct {
				Current string `json:"currentPassword"`
				Next    string `json:"newPassword"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			if err := s.ChangePassword(c.Request.Context(), session, input.Current, input.Next); err != nil {
				protocol.IdentityError(c, err)
				return
			}
			http.SetCookie(c.Writer, &http.Cookie{Name: identity.CookieName(domain), Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
			c.Status(204)
		})
	}
}
