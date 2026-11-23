package merchant

import (
	"net/http"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func RegisterTaskInputSupplements(r *gin.Engine, auth *identity.Service, service *application.TaskInputSupplements) {
	g := r.Group("/api/v1/workspaces/:wid/projects/:project",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	g.GET("/input-supplements", func(c *gin.Context) {
		if service == nil {
			protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		out, err := service.MerchantList(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": out})
	})
	g.POST("/marketing-requests/:task/input-supplement", func(c *gin.Context) {
		if service == nil {
			protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		in := application.TaskInputCommand{Revision: -1}
		if !protocol.DecodeLimited(c, &in, 32<<10) {
			return
		}
		target := application.TaskInputTarget{WorkspaceID: c.Param("wid"), ProjectID: c.Param("project"), TaskID: c.Param("task")}
		out, err := service.Submit(c.Request.Context(), workspaceSession(c), target, in)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}
