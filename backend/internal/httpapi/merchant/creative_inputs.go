package merchant

import (
	"encoding/json"
	"errors"
	"strconv"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func registerCreativeInputs(g *gin.RouterGroup, s *creation.Service) {
	failure := func(c *gin.Context, err error) {
		if errors.Is(err, creation.ErrUnavailable) {
			protocol.PublicError(c, 503, "CREATIVE_DRAFT_UNAVAILABLE", "creative.draftUnavailable")
		} else {
			protocol.IdentityError(c, err)
		}
	}
	g.GET("/:wid/creative-drafts", func(c *gin.Context) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil {
			failure(c, identity.ErrInvalid)
			return
		}
		page, err := s.ListInputs(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("cursor"), limit)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/creative-drafts/:draft", func(c *gin.Context) {
		out, err := s.GetInput(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("draft"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.PUT("/:wid/creative-drafts/:draft", func(c *gin.Context) {
		var in creation.InputWrite
		if !protocol.DecodeLimited(c, &in, 128<<10) {
			return
		}
		out, err := s.SaveInput(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("draft"), in)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.GET("/:wid/creative-drafts/:draft/summary", func(c *gin.Context) {
		out, err := s.SummarizeInput(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("draft"), c.Query("revision"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.GET("/:wid/creative-input-skills", func(c *gin.Context) {
		versions := []string{}
		if values, supplied := c.Request.URL.Query()["skillVersionId"]; supplied {
			versions = append(versions, values...)
		}
		items, err := s.InputSkills(c.Request.Context(), workspaceSession(c), c.Param("wid"), versions...)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, gin.H{"items": items})
	})
	g.GET("/:wid/projects/:project/storyboard", func(c *gin.Context) {
		out, err := s.GetStoryboard(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.PUT("/:wid/projects/:project/storyboard", func(c *gin.Context) {
		var in struct {
			ExpectedRevision string          `json:"expectedRevision"`
			Content          json.RawMessage `json:"content"`
		}
		if !protocol.DecodeLimited(c, &in, 256<<10) {
			return
		}
		expected, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
		if err != nil {
			failure(c, identity.ErrInvalid)
			return
		}
		out, err := s.SaveStoryboard(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in.Content, expected)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/:wid/projects/:project/storyboard/:id/confirm", func(c *gin.Context) {
		if err := s.ConfirmStoryboard(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id")); err != nil {
			failure(c, err)
			return
		}
		c.Status(204)
	})
	g.POST("/:wid/projects/:project/storyboard/:id/revisions", func(c *gin.Context) {
		var in struct {
			ExpectedRevision string          `json:"expectedRevision"`
			Content          json.RawMessage `json:"content"`
		}
		if !protocol.DecodeLimited(c, &in, 256<<10) {
			return
		}
		expected, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
		if err != nil {
			failure(c, identity.ErrInvalid)
			return
		}
		out, err := s.ForkStoryboard(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("id"), in.Content, expected)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})
}
