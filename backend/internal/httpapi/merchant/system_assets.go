package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"errors"
	"github.com/gin-gonic/gin"
	"strconv"
)

// System assets are maintained by the platform only; merchants browse, preview
// and select them. There are no merchant create, archive or share-link routes.
func registerSystemAssets(g *gin.RouterGroup, s *assets.Service) {
	failure := func(c *gin.Context, err error) {
		switch {
		case errors.Is(err, assets.ErrSystemAssetsClosed):
			protocol.PublicError(c, 403, "SYSTEM_ASSETS_CLOSED", "systemAsset.closed")
		case errors.Is(err, assets.ErrSystemAssetArchived):
			protocol.PublicError(c, 409, "SYSTEM_ASSET_ARCHIVED", "systemAsset.archived")
		case errors.Is(err, assets.ErrSystemAssetNotPreviewable):
			protocol.PublicError(c, 403, "SYSTEM_ASSET_NOT_PREVIEWABLE", "systemAsset.notPreviewable")
		case errors.Is(err, assets.ErrSystemAssetNotUsable):
			protocol.PublicError(c, 403, "SYSTEM_ASSET_NOT_USABLE", "systemAsset.notUsable")
		case errors.Is(err, assets.ErrUnavailable):
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
		default:
			protocol.IdentityError(c, err)
		}
	}
	g.GET("/:wid/system-assets", func(c *gin.Context) {
		n, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
		if err != nil {
			failure(c, identity.ErrInvalid)
			return
		}
		page, err := s.ListSystemAssets(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("kind"), c.Query("q"), c.Query("cursor"), n)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/system-assets/:aid/preview", func(c *gin.Context) {
		raw, mime, err := s.SystemAssetPreview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("aid"))
		if err != nil {
			failure(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(200, mime, raw)
	})
	g.POST("/:wid/system-assets/:aid/selections", func(c *gin.Context) {
		var in assets.SystemAssetSelection
		if !protocol.Decode(c, &in) {
			return
		}
		ref, created, err := s.SelectSystemAsset(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("aid"), in)
		if err != nil {
			failure(c, err)
			return
		}
		status := 200
		if created {
			status = 201
		}
		c.JSON(status, ref)
	})
	g.GET("/:wid/projects/:project/system-assets", func(c *gin.Context) {
		out, err := s.ListProjectSystemAssets(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
}
