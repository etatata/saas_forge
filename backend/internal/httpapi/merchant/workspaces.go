package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workspace"
	"github.com/gin-gonic/gin"
	"strconv"
)

func registerWorkspaces(r *gin.Engine, s *identity.Service, uploadService *assets.Service, catalogService *catalog.Service, creative *creation.Service, workspaces func(identity.Session) *workspace.Service) {
	g := r.Group("/api/v1/workspaces", middleware.BrowserPolicy(s, identity.Merchant), middleware.RequireSession(s, identity.Merchant, "merchantSession"))
	registerTeam(g, s)
	registerUploads(g, uploadService)
	registerCreativeInputs(g, creative)
	registerCreativeSkills(g, catalogService)
	// Keep contracted routes present when storage is unconfigured. A router 404
	// would be indistinguishable from a missing workspace to merchant clients.
	assetRoutes := g.Group("", func(c *gin.Context) {
		if uploadService == nil {
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
			c.Abort()
		}
	})
	registerAssetProfiles(assetRoutes, uploadService)
	registerAssetLicenses(assetRoutes, uploadService)
	registerSystemAssets(assetRoutes, uploadService)
	registerExplore(assetRoutes, catalogService)
	if catalogService != nil {
		registerWorkspaceCatalog(g, catalogService)
	}
	g.POST("/ensure", func(c *gin.Context) {
		service, actor := workspaceCapability(c, workspaces)
		if service == nil {
			return
		}
		w, err := service.EnsureWorkspace(c.Request.Context(), actor)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, w)
	})
	g.GET("", func(c *gin.Context) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		service, actor := workspaceCapability(c, workspaces)
		if service == nil {
			return
		}
		page, err := service.ListWorkspacePage(c.Request.Context(), actor, c.Query("cursor"), limit)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid", func(c *gin.Context) {
		service, actor := workspaceCapability(c, workspaces)
		if service == nil {
			return
		}
		w, err := service.GetWorkspace(c.Request.Context(), actor, c.Param("wid"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, w)
	})
	g.POST("", func(c *gin.Context) {
		var input struct {
			Name string `json:"name"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		service, actor := workspaceCapability(c, workspaces)
		if service == nil {
			return
		}
		w, err := service.CreateWorkspace(c.Request.Context(), actor, input.Name, c.GetHeader("Idempotency-Key"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(201, w)
	})
	g.PATCH("/:wid", func(c *gin.Context) {
		var input struct {
			Name             string `json:"name"`
			ExpectedRevision string `json:"expectedRevision"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		service, actor := workspaceCapability(c, workspaces)
		if service == nil {
			return
		}
		w, err := service.RenameWorkspace(c.Request.Context(), actor, c.Param("wid"), input.Name, input.ExpectedRevision)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, w)
	})
}

func workspaceCapability(c *gin.Context, factory func(identity.Session) *workspace.Service) (*workspace.Service, kernel.Actor) {
	session := workspaceSession(c)
	actor := kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID}
	if factory != nil {
		if service := factory(session); service != nil {
			return service, actor
		}
	}
	protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
	return nil, actor
}

func workspaceSession(c *gin.Context) identity.Session {
	return middleware.SessionFrom(c, "merchantSession")
}
