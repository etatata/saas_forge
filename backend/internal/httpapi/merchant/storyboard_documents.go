package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"errors"
	"github.com/gin-gonic/gin"
)

func RegisterStoryboardDocumentsOnRouter(r *gin.Engine, auth *identity.Service, s *creation.Service) {
	g := r.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	registerStoryboardDocuments(g, s)
}
func registerStoryboardDocuments(g *gin.RouterGroup, s *creation.Service) {
	path := "/:wid/projects/:project/storyboard/document"
	respond := func(c *gin.Context, out creation.StoryboardDocument, err error) {
		c.Header("Cache-Control", "no-store")
		if err != nil {
			storyboardFailure(c, err)
			return
		}
		c.JSON(200, out)
	}
	g.GET(path, func(c *gin.Context) {
		out, e := s.GetDocument(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		respond(c, out, e)
	})
	g.GET(path+"/versions/:revision", func(c *gin.Context) {
		out, e := s.GetDocumentVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("revision"))
		respond(c, out, e)
	})
	g.PUT(path, func(c *gin.Context) {
		var in creation.DocumentWrite
		if !protocol.DecodeLimited(c, &in, 256<<10) {
			return
		}
		out, e := s.SaveDocument(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		respond(c, out, e)
	})
	g.POST(path+"/confirm", func(c *gin.Context) {
		var in creation.DocumentConfirmation
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, e := s.ConfirmDocument(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		respond(c, out, e)
	})
	g.POST(path+"/narration-alignment-candidates", func(c *gin.Context) {
		var in creation.NarrationAlignmentInput
		if !protocol.DecodeLimited(c, &in, 256<<10) {
			return
		}
		out, err := s.PreviewNarrationAlignment(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		c.Header("Cache-Control", "no-store")
		if err != nil {
			storyboardFailure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.PUT(path+"/narration-alignment", func(c *gin.Context) {
		var in creation.NarrationAlignmentCandidate
		if !protocol.DecodeLimited(c, &in, 512<<10) {
			return
		}
		out, err := s.AdoptNarrationAlignment(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		respond(c, out, err)
	})
}

func storyboardFailure(c *gin.Context, err error) {
	var blocked *assets.LicenseBlockedError
	switch {
	case errors.Is(err, creation.ErrRequestRegionRequired):
		protocol.PublicError(c, 409, "REQUEST_REGION_REQUIRED", "creation.requestRegionRequired")
	case errors.Is(err, creation.ErrRequestRegionMismatch):
		protocol.PublicError(c, 409, "REQUEST_REGION_MISMATCH", "creation.requestRegionMismatch")
	case errors.As(err, &blocked), errors.Is(err, assets.ErrLicenseCheckRequired):
		protocol.PublicError(c, 409, "LICENSE_BLOCKED", "license.blocked")
	case errors.Is(err, creation.ErrUnavailable), errors.Is(err, assets.ErrUnavailable):
		protocol.PublicError(c, 503, "STORYBOARD_UNAVAILABLE", "storyboard.unavailable")
	default:
		protocol.IdentityError(c, err)
	}
}
