package merchant

import (
	"dianying.local/backend/internal/httpapi/auth"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func registerAuth(r *gin.Engine, s *identity.Service) {
	auth.Register(r, s, identity.Merchant, func(g *gin.RouterGroup) {

		registerInvitationEntry(g, s)
		registerProfile(g, s)
		g.POST("/register", func(c *gin.Context) {
			var input struct {
				Email    string `json:"email"`
				Password string `json:"password"`
				Token    string `json:"token"`
			}
			if !protocol.Decode(c, &input) {
				return
			}
			result, err := s.RegisterInvited(c.Request.Context(), input.Email, input.Password, input.Token, c.GetHeader("Idempotency-Key"), c.ClientIP())
			if err != nil {
				protocol.IdentityError(c, err)
				return
			}
			c.JSON(201, result)
		})
	})
}
