package merchant

import (
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/protocol"
	"github.com/gin-gonic/gin"
)

func registerCreativeSkills(g *gin.RouterGroup, s *catalog.Service) {
	if s == nil {
		return
	}
	g.GET("/:wid/creative-skills", func(c *gin.Context) {
		items, err := s.SearchSkills(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("q"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, items)
	})
	g.POST("/:wid/creative-skills/:id/favorite", func(c *gin.Context) {
		if err := s.FavoriteSkill(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id")); err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.Status(204)
	})
}
