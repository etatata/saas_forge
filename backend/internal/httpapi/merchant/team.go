package merchant

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"strconv"
)

func teamLimit(c *gin.Context) (int, bool) {
	v, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil {
		protocol.IdentityError(c, identity.ErrInvalid)
		return 0, false
	}
	return v, true
}
func registerTeam(g *gin.RouterGroup, s *identity.Service) {
	g.GET("/:wid/members", func(c *gin.Context) {
		limit, ok := teamLimit(c)
		if !ok {
			return
		}
		page, err := s.ListTeamMembers(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("q"), c.Query("cursor"), limit)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/invitations", func(c *gin.Context) {
		limit, ok := teamLimit(c)
		if !ok {
			return
		}
		page, err := s.ListTeamInvitations(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("cursor"), limit)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.POST("/:wid/invitations", func(c *gin.Context) {
		var input struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		result, err := s.IssueWorkspaceInvite(c.Request.Context(), workspaceSession(c), c.Param("wid"), input.Email, input.Role, c.GetHeader("Idempotency-Key"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(201, result)
	})
	g.DELETE("/:wid/invitations/:iid", func(c *gin.Context) {
		if err := s.RevokeWorkspaceInvite(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("iid")); err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.Status(204)
	})
	g.PATCH("/:wid/members/:uid", func(c *gin.Context) {
		var input struct {
			Role             string `json:"role"`
			ExpectedRevision string `json:"expectedRevision"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		member, err := s.UpdateWorkspaceMember(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("uid"), input.Role, input.ExpectedRevision)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, member)
	})
	g.DELETE("/:wid/members/:uid", func(c *gin.Context) {
		var input struct {
			ExpectedRevision string `json:"expectedRevision"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		if err := s.RemoveWorkspaceMember(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("uid"), input.ExpectedRevision); err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.Status(204)
	})
}
func registerInvitationEntry(g *gin.RouterGroup, s *identity.Service) {
	g.POST("/invitations/preview", func(c *gin.Context) {
		var input struct {
			Token string `json:"token"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		preview, err := s.PreviewWorkspaceInvite(c.Request.Context(), input.Token)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, preview)
	})
	g.POST("/invitations/accept", func(c *gin.Context) {
		session, ok := protocol.CurrentSession(c, s, identity.Merchant)
		if !ok {
			return
		}
		var input struct {
			Token string `json:"token"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		result, err := s.AcceptWorkspaceInvite(c.Request.Context(), session, input.Token, c.GetHeader("Idempotency-Key"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, result)
	})
}
