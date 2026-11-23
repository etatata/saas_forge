package admin

import (
	"context"
	"errors"
	"net/http"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

type DAGRecoveryCommand struct {
	ActionID    string `json:"actionId"`
	GraphID     string `json:"graphId"`
	SourceCycle int64  `json:"sourceCycle,string"`
}

var ErrDAGRecoveryUnavailable = errors.New("DAG recovery unavailable")

type DAGRecoveryTarget struct{ WorkspaceID, ProjectID, TaskID string }
type DAGRecoveryActions struct {
	Read    func(context.Context, identity.Session, DAGRecoveryTarget) (any, error)
	Recover func(context.Context, identity.Session, DAGRecoveryTarget, DAGRecoveryCommand) (any, error)
}

func RegisterDAGRecovery(r *gin.Engine, auth *identity.Service, actions DAGRecoveryActions) {
	g := r.Group("/api/v1/admin/workspaces/:id/projects/:project/tasks/:task/dag-recovery",
		middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	target := func(c *gin.Context) DAGRecoveryTarget {
		return DAGRecoveryTarget{WorkspaceID: c.Param("id"), ProjectID: c.Param("project"), TaskID: c.Param("task")}
	}
	g.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if actions.Read == nil || actions.Recover == nil {
			protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
			c.Abort()
		}
	})
	g.GET("", func(c *gin.Context) {
		out, err := actions.Read(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), target(c))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.POST("", func(c *gin.Context) {
		var in DAGRecoveryCommand
		if !protocol.DecodeLimited(c, &in, 2048) {
			return
		}
		out, err := actions.Recover(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), target(c), in)
		if err != nil {
			if errors.Is(err, ErrDAGRecoveryUnavailable) {
				protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
				return
			}
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}
