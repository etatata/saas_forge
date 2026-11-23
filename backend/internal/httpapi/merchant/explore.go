package merchant

import (
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/protocol"
	"github.com/gin-gonic/gin"
)

func registerExplore(g *gin.RouterGroup, s *catalog.Service) {
	failure := func(c *gin.Context, err error) { protocol.IdentityError(c, err) }
	g.GET("/:wid/explore/templates", func(c *gin.Context) {
		items, err := s.ListExplore(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("category"), c.Query("q"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, items)
	})
	g.GET("/:wid/explore/favorites", func(c *gin.Context) {
		items, err := s.ListTemplateFavorites(c.Request.Context(), workspaceSession(c), c.Param("wid"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, items)
	})
	g.POST("/:wid/explore/templates/:id/favorite", func(c *gin.Context) {
		if err := s.FavoriteTemplate(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id")); err != nil {
			failure(c, err)
			return
		}
		c.Status(204)
	})
	g.POST("/:wid/explore/templates/:id/use", func(c *gin.Context) {
		var input struct {
			Action string `json:"action"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		out, err := s.UseTemplate(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id"), input.Action)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
}
