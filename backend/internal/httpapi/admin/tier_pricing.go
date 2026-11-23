package admin

import (
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func registerAdminTierPricing(g *gin.RouterGroup, s *catalog.Service, session func(*gin.Context) identity.Session, respond func(*gin.Context, int, any, error)) {
	g.GET("/catalog/tiers", func(c *gin.Context) {
		items, err := s.ListTierReleases(c.Request.Context(), session(c))
		respond(c, 200, items, err)
	})
	g.GET("/catalog/tiers/:tierId/releases", func(c *gin.Context) {
		items, err := s.TierReleaseHistory(c.Request.Context(), session(c), c.Param("tierId"))
		respond(c, 200, items, err)
	})
	g.POST("/catalog/tiers", func(c *gin.Context) {
		var input struct {
			Draft catalog.TierConfigDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 128<<10) {
			return
		}
		r, err := s.SaveTierDraft(c.Request.Context(), session(c), "", "", input.Draft)
		respond(c, 201, r, err)
	})
	g.POST("/catalog/tiers/:tierId/versions", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string                  `json:"expectedRevision"`
			Draft            catalog.TierConfigDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 128<<10) {
			return
		}
		r, err := s.SaveTierDraft(c.Request.Context(), session(c), c.Param("tierId"), input.ExpectedRevision, input.Draft)
		respond(c, 201, r, err)
	})
	g.POST("/catalog/tier-releases/:releaseId/publish", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string `json:"expectedRevision"`
			ExceptionReason  string `json:"exceptionReason"`
		}
		if !protocol.DecodeLimited(c, &input, 4<<10) {
			return
		}
		r, err := s.PublishTierRelease(c.Request.Context(), session(c), c.Param("releaseId"), input.ExpectedRevision, input.ExceptionReason)
		respond(c, 200, r, err)
	})
	g.GET("/catalog/package-prices", func(c *gin.Context) {
		items, err := s.ListPackagePrices(c.Request.Context(), session(c))
		respond(c, 200, items, err)
	})
	g.POST("/catalog/package-prices", func(c *gin.Context) {
		var input struct {
			ExpectedVersion string                    `json:"expectedVersion"`
			Draft           catalog.PackagePriceDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 8<<10) {
			return
		}
		r, err := s.SavePackagePriceDraft(c.Request.Context(), session(c), input.ExpectedVersion, input.Draft)
		respond(c, 201, r, err)
	})
	g.POST("/catalog/package-prices/:versionId/publish", func(c *gin.Context) {
		var input struct {
			ExceptionReason string `json:"exceptionReason"`
		}
		if !protocol.DecodeLimited(c, &input, 4<<10) {
			return
		}
		r, err := s.PublishPackagePrice(c.Request.Context(), session(c), c.Param("versionId"), input.ExceptionReason)
		respond(c, 200, r, err)
	})
}
