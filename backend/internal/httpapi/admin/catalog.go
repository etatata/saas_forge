package admin

import (
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"strconv"
)

// Every catalog console route checks its own permission inside the service call.
func registerAdminCatalog(g *gin.RouterGroup, s *catalog.Service, session func(*gin.Context) identity.Session) {
	respond := func(c *gin.Context, status int, value any, err error) {
		if err != nil {
			protocol.CatalogError(c, err)
			return
		}
		c.JSON(status, value)
	}
	registerAdminTierPricing(g, s, session, respond)
	g.GET("/catalog/templates", func(c *gin.Context) {
		items, err := s.ListContent(c.Request.Context(), session(c))
		respond(c, 200, gin.H{"items": items}, err)
	})
	g.GET("/catalog/templates/:id", func(c *gin.Context) {
		item, err := s.Content(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, item, err)
	})
	g.POST("/catalog/templates", func(c *gin.Context) {
		var input struct {
			Code  string               `json:"code"`
			Draft catalog.ContentDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 64<<10) {
			return
		}
		item, err := s.CreateContent(c.Request.Context(), session(c), input.Code, input.Draft)
		respond(c, 201, item, err)
	})
	g.POST("/catalog/templates/:id/versions", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string               `json:"expectedRevision"`
			Draft            catalog.ContentDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 64<<10) {
			return
		}
		item, err := s.SaveContent(c.Request.Context(), session(c), c.Param("id"), input.ExpectedRevision, input.Draft)
		respond(c, 201, item, err)
	})
	g.POST("/catalog/templates/:id/publish", func(c *gin.Context) {
		var input struct{ ExpectedRevision, VersionID, Reason string }
		if !protocol.DecodeLimited(c, &input, 8<<10) {
			return
		}
		item, err := s.PublishContent(c.Request.Context(), session(c), c.Param("id"), input.ExpectedRevision, input.VersionID, input.Reason)
		respond(c, 200, item, err)
	})
	g.POST("/catalog/templates/:id/listing", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string `json:"expectedRevision"`
			Listed           bool   `json:"listed"`
			SortOrder        int    `json:"sortOrder"`
			Reason           string `json:"reason"`
		}
		if !protocol.DecodeLimited(c, &input, 8<<10) {
			return
		}
		item, err := s.SetContentListing(c.Request.Context(), session(c), c.Param("id"), input.ExpectedRevision, input.Listed, input.SortOrder, input.Reason)
		respond(c, 200, item, err)
	})
	g.GET("/catalog/skill-options", func(c *gin.Context) {
		options, err := s.SkillOptions(c.Request.Context(), session(c))
		respond(c, 200, options, err)
	})
	g.GET("/catalog/skills", func(c *gin.Context) {
		n, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		page, err := s.ListSkills(c.Request.Context(), session(c), catalog.SkillQuery{Search: c.Query("q"), Publication: c.Query("publication"), Cursor: c.Query("cursor"), Limit: n})
		respond(c, 200, page, err)
	})
	g.POST("/catalog/skills", func(c *gin.Context) {
		var input struct {
			Code  string             `json:"code"`
			Draft catalog.SkillDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 64<<10) {
			return
		}
		detail, err := s.CreateSkill(c.Request.Context(), session(c), input.Code, input.Draft)
		respond(c, 201, detail, err)
	})
	g.GET("/catalog/skills/:id", func(c *gin.Context) {
		detail, err := s.Skill(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, detail, err)
	})
	g.POST("/catalog/skills/:id/versions", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string             `json:"expectedRevision"`
			Draft            catalog.SkillDraft `json:"draft"`
		}
		if !protocol.DecodeLimited(c, &input, 64<<10) {
			return
		}
		detail, err := s.SaveSkillDraft(c.Request.Context(), session(c), c.Param("id"), input.ExpectedRevision, input.Draft)
		respond(c, 201, detail, err)
	})
	g.GET("/catalog/skills/:id/versions/:versionId/preview", func(c *gin.Context) {
		preview, err := s.PreviewSkill(c.Request.Context(), session(c), c.Param("id"), c.Param("versionId"))
		respond(c, 200, preview, err)
	})
	g.POST("/catalog/skills/:id/publish", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string `json:"expectedRevision"`
			VersionID        string `json:"versionId"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		detail, err := s.PublishSkill(c.Request.Context(), session(c), c.Param("id"), input.ExpectedRevision, input.VersionID)
		respond(c, 200, detail, err)
	})
	g.POST("/catalog/verifications", func(c *gin.Context) {
		var input catalog.VerificationInput
		if !protocol.DecodeLimited(c, &input, 128<<10) {
			return
		}
		verification, err := s.RecordVerification(c.Request.Context(), session(c), input)
		respond(c, 201, verification, err)
	})
	g.GET("/catalog/verifications", func(c *gin.Context) {
		items, err := s.ListVerifications(c.Request.Context(), session(c), c.Query("capability"))
		respond(c, 200, items, err)
	})
	g.POST("/catalog/skills/:id/status", func(c *gin.Context) {
		var input struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		result, err := s.SetSkillStatus(c.Request.Context(), session(c), c.Param("id"), input.Status, input.Reason)
		respond(c, 200, result, err)
	})
	g.GET("/catalog/skills/:id/template-dependencies", func(c *gin.Context) {
		items, err := s.SkillTemplateDependencies(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, items, err)
	})
}
