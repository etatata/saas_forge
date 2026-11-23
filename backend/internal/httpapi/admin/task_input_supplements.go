package admin

import (
	"context"
	"net/http"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

type TaskInputCommand struct {
	ActionID     string `json:"actionId"`
	RequestID    string `json:"requestId,omitempty"`
	SubmissionID string `json:"submissionId,omitempty"`
	Revision     int64  `json:"revision"`
	Text         string `json:"text,omitempty"`
	Decision     string `json:"decision,omitempty"`
}

type TaskInputActions struct {
	Read    func(context.Context, identity.Session, string, string, string) (any, error)
	Request func(context.Context, identity.Session, string, string, string, TaskInputCommand) (any, error)
	Review  func(context.Context, identity.Session, string, string, string, TaskInputCommand) (any, error)
}

func RegisterTaskInputSupplements(r *gin.Engine, auth *identity.Service, actions TaskInputActions) {
	g := r.Group("/api/v1/admin/workspaces/:id/projects/:project/marketing-requests/:task/input-supplement",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	g.GET("", func(c *gin.Context) {
		if actions.Read == nil {
			protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		out, err := actions.Read(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("project"), c.Param("task"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	mutate := func(action func(context.Context, identity.Session, string, string, string, TaskInputCommand) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			if action == nil {
				protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
				return
			}
			in := TaskInputCommand{Revision: -1}
			if !protocol.DecodeLimited(c, &in, 32<<10) {
				return
			}
			out, err := action(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("project"), c.Param("task"), in)
			if err != nil {
				protocol.IdentityError(c, err)
				return
			}
			c.JSON(http.StatusOK, out)
		}
	}
	g.POST("", mutate(actions.Request))
	g.POST("/review", mutate(actions.Review))
}
