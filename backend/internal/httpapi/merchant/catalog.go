package merchant

import (
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/protocol"
	"github.com/gin-gonic/gin"
)

// Merchants read only published versions of active skills; anything else is 404.
func registerWorkspaceCatalog(g *gin.RouterGroup, s *catalog.Service) {
	g.GET("/:wid/catalog/skills/:id", func(c *gin.Context) {
		skill, err := s.PublishedSkill(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id"))
		if err != nil {
			protocol.CatalogError(c, err)
			return
		}
		c.JSON(200, skill)
	})
	g.GET("/:wid/catalog/skill-versions/:versionId", func(c *gin.Context) {
		skill, err := s.PublishedSkillVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("versionId"))
		if err != nil {
			protocol.CatalogError(c, err)
			return
		}
		c.JSON(200, skill)
	})
}
