package admin

import (
	"dianying.local/backend/internal/httpapi/auth"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func registerAuth(r *gin.Engine, s *identity.Service) {
	auth.Register(r, s, identity.Admin, func(g *gin.RouterGroup) { registerAdminActivation(g, s) })
}
