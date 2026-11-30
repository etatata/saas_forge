package admin

import (
	"context"
	"github.com/gin-gonic/gin"
	"net/http"
	"saasforge.local/backend/internal/platformconfig"
	"strconv"
	"strings"
)

type storageControl interface {
	ChangeStorageMaintenance(context.Context, string, int64, int64, string, string, string) error
	StorageStatus(context.Context, int64) (platformconfig.StorageCutoverStatus, error)
	ProbeStorage(context.Context, int64, int64, string, string, string) (platformconfig.StorageProbe, error)
}
type storageCommand struct {
	Revision         int64  `json:"revision"`
	ExpectedRevision int64  `json:"expectedRevision"`
	Reason           string `json:"reason"`
}

func registerStorageControl(router *gin.Engine, deps Dependencies, authorize func(*gin.Context, string, bool) bool) {
	const prefix = "/api/v1/admin/platform-config/storage"
	get := func(c *gin.Context, write bool) (storageControl, bool) {
		permission := "platform-config.read"
		if write {
			permission = "platform-config.configure"
		}
		if !authorize(c, permission, write) {
			return nil, false
		}
		control, ok := deps.PlatformConfig.(storageControl)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "storage_control_unavailable"})
		}
		return control, ok
	}
	respond := func(c *gin.Context, control storageControl, revision int64) {
		status, err := control.StorageStatus(c.Request.Context(), revision)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "storage_control_unavailable"})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, status)
	}
	router.GET(prefix+"/cutover", func(c *gin.Context) {
		ctrl, ok := get(c, false)
		if !ok {
			return
		}
		rev, err := strconv.ParseInt(c.DefaultQuery("revision", "0"), 10, 64)
		if err != nil || rev < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "storage_invalid_revision"})
			return
		}
		respond(c, ctrl, rev)
	})
	command := func(action string) gin.HandlerFunc {
		return func(c *gin.Context) {
			ctrl, ok := get(c, true)
			if !ok {
				return
			}
			var in storageCommand
			key := c.GetHeader("Idempotency-Key")
			if c.ShouldBindJSON(&in) != nil || in.Revision < 1 || in.ExpectedRevision < 0 || strings.TrimSpace(in.Reason) == "" || key == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "storage_invalid_command"})
				return
			}
			ctx := c.Request.Context()
			actor := c.GetString("admin_actor_id")
			var err error
			if action == "probe" {
				_, err = ctrl.ProbeStorage(ctx, in.Revision, in.ExpectedRevision, actor, in.Reason, key)
			} else {
				err = ctrl.ChangeStorageMaintenance(ctx, action, in.Revision, in.ExpectedRevision, actor, in.Reason, key)
			}
			if err != nil {
				c.JSON(http.StatusConflict, gin.H{"error": "storage_" + action + "_failed"})
				return
			}
			respond(c, ctrl, in.Revision)
		}
	}
	router.POST(prefix+"/probe", command("probe"))
	for _, action := range []string{"open", "cancel", "confirm"} {
		router.POST(prefix+"/maintenance/"+action, command(action))
	}
}
