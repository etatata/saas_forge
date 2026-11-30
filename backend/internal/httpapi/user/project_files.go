package user

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"saasforge.local/backend/internal/filevault/port"
	files "saasforge.local/backend/internal/filevault/usecase"
	"saasforge.local/backend/internal/workspace"
)

func registerProjectFiles(router *gin.Engine, deps Dependencies) {
	g := router.Group("/api/v1/workspaces/:workspaceId/files")
	g.Use(func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok {
			c.Abort()
			return
		}
		write := c.Request.Method != http.MethodGet
		if write && !requireCSRF(c) {
			c.Abort()
			return
		}
		if !requireWorkspace(c, deps.Workspace) {
			c.Abort()
			return
		}
		space, err := deps.Workspace.GetWorkspace(session.UserID, c.Param("workspaceId"))
		if err != nil {
			writeWorkspaceError(c, err)
			c.Abort()
			return
		}
		if write && (space.Restricted || space.Role == "viewer") {
			writeWorkspaceError(c, workspace.ErrForbidden)
			c.Abort()
			return
		}
		if deps.ProjectFiles == nil {
			writeProjectError(c, files.ErrMaintenance)
			c.Abort()
			return
		}
		noStore(c)
		c.Set("fileUser", session.UserID)
		c.Next()
	})
	send := func(c *gin.Context, out any, err error) {
		if err != nil {
			writeProjectError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	}
	g.GET("", func(c *gin.Context) {
		list, err := deps.ProjectFiles.List(c.Request.Context(), c.Param("workspaceId"))
		if list == nil {
			list = []files.File{}
		}
		send(c, gin.H{"items": list}, err)
	})
	g.POST("/uploads", func(c *gin.Context) {
		var i files.FileInput
		if err := c.ShouldBindJSON(&i); err != nil {
			writeProjectError(c, files.ErrInput)
			return
		}
		u, err := deps.ProjectFiles.Create(c.Request.Context(), c.Param("workspaceId"), c.GetString("fileUser"), c.GetHeader("Idempotency-Key"), i)
		if err != nil {
			writeProjectError(c, err)
			return
		}
		c.JSON(http.StatusCreated, u)
	})
	g.GET("/uploads/:upload", func(c *gin.Context) {
		u, err := deps.ProjectFiles.Status(c.Request.Context(), c.Param("workspaceId"), c.GetString("fileUser"), c.Param("upload"))
		send(c, u, err)
	})
	g.POST("/uploads/:upload/parts/:part", func(c *gin.Context) {
		n, err := strconv.ParseInt(c.Param("part"), 10, 32)
		if err != nil {
			writeProjectError(c, files.ErrInput)
			return
		}
		grant, err := deps.ProjectFiles.Part(c.Request.Context(), c.Param("workspaceId"), c.GetString("fileUser"), c.Param("upload"), int32(n))
		send(c, grant, err)
	})
	g.POST("/uploads/:upload/complete", func(c *gin.Context) {
		var input struct {
			Parts []port.CompletedPart `json:"parts"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		if err := c.ShouldBindJSON(&input); err != nil {
			writeProjectError(c, files.ErrInput)
			return
		}
		u, err := deps.ProjectFiles.Complete(c.Request.Context(), c.Param("workspaceId"), c.GetString("fileUser"), c.Param("upload"), input.Parts)
		send(c, u, err)
	})
	g.DELETE("/uploads/:upload", func(c *gin.Context) {
		if err := deps.ProjectFiles.Cancel(c.Request.Context(), c.Param("workspaceId"), c.GetString("fileUser"), c.Param("upload")); err != nil {
			writeProjectError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	g.GET("/:file/access", func(c *gin.Context) {
		grant, err := deps.ProjectFiles.Access(c.Request.Context(), c.Param("workspaceId"), c.Param("file"), c.Query("intent"))
		send(c, grant, err)
	})
	g.DELETE("/:file", func(c *gin.Context) {
		if err := deps.ProjectFiles.Delete(c.Request.Context(), c.Param("workspaceId"), c.Param("file")); err != nil {
			writeProjectError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}
func writeProjectError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "FILE_UNAVAILABLE"
	switch {
	case errors.Is(err, files.ErrInput):
		status, code = http.StatusBadRequest, "INVALID_REQUEST"
	case errors.Is(err, files.ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, port.ErrMissing):
		status, code = http.StatusNotFound, "FILE_MISSING"
	case errors.Is(err, files.ErrConflict):
		status, code = http.StatusConflict, "CONFLICT"
	case errors.Is(err, files.ErrIntegrity):
		status, code = http.StatusUnprocessableEntity, "FILE_INTEGRITY"
	case errors.Is(err, files.ErrMaintenance):
		code = "STORAGE_MAINTENANCE"
	}
	writeAPIError(c, status, code, "files."+code)
}
