package admin

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"saasforge.local/backend/internal/identity"
)

func registerAdminDirectory(router *gin.Engine, auth AuthService) {
	group := router.Group("/api/v1/admin/admins", func(c *gin.Context) {
		if !adminRequestAllowed(c, auth, false) {
			return
		}
		session, ok := currentAdmin(c, auth)
		if !ok {
			return
		}
		c.Set("directory_session", session)
		c.Next()
	})
	group.GET("", func(c *gin.Context) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil || limit < 1 || limit > 100 {
			authFailure(c, identity.ErrInvalid)
			return
		}
		result, err := auth.ListAdmins(c.Request.Context(), c.MustGet("directory_session").(identity.Session), c.Query("cursor"), limit)
		if err != nil {
			authFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	})
	group.GET("/:adminId", func(c *gin.Context) {
		result, err := auth.GetAdmin(c.Request.Context(), c.MustGet("directory_session").(identity.Session), c.Param("adminId"))
		if err != nil {
			authFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	})
}
