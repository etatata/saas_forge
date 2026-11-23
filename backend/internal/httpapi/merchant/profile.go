package merchant

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"mime"
	"net/http"
)

func registerProfile(g *gin.RouterGroup, s *identity.Service) {
	g.GET("/profile", func(c *gin.Context) {
		session, ok := protocol.CurrentSession(c, s, identity.Merchant)
		if !ok {
			return
		}
		p, err := s.GetProfile(c.Request.Context(), session)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.PATCH("/profile", func(c *gin.Context) {
		session, ok := protocol.CurrentSession(c, s, identity.Merchant)
		if !ok {
			return
		}
		var input identity.ProfileInput
		if !protocol.Decode(c, &input) {
			return
		}
		p, err := s.UpdateProfile(c.Request.Context(), session, input)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.POST("/profile/avatar", func(c *gin.Context) {
		session, ok := protocol.CurrentSession(c, s, identity.Merchant)
		if !ok {
			return
		}
		media, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err != nil || (media != "image/png" && media != "image/jpeg") {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 5*1024*1024+1)
		p, err := s.UploadAvatar(c.Request.Context(), session, c.GetHeader("X-Profile-Revision"), c.Request.Body)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.GET("/profile/avatar/:version", func(c *gin.Context) {
		session, ok := protocol.CurrentSession(c, s, identity.Merchant)
		if !ok {
			return
		}
		data, err := s.ReadAvatar(c.Request.Context(), session, c.Param("version"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.Header("Content-Disposition", "inline")
		c.Data(200, "image/png", data)
	})
}
