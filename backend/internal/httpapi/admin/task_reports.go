package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"github.com/gin-gonic/gin"
)

func RegisterTaskReports(r *gin.Engine, auth *identity.Service, reports func(identity.Session) *monitoring.TaskReports) {
	group := r.Group("/api/v1/admin/video-task-reports", middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	service := func(c *gin.Context) *monitoring.TaskReports {
		if reports == nil {
			return nil
		}
		return reports(middleware.SessionFrom(c, "adminSession"))
	}
	group.POST("/:id/exports", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var in monitoring.TaskReportExportRequest
		if !protocol.DecodeLimited(c, &in, 1024) {
			return
		}
		export, err := service(c).PrepareExport(c.Request.Context(), c.Param("id"), in)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusCreated, export)
	})
	group.GET("/:id/exports/:exportId", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		data, err := service(c).DownloadExport(c.Request.Context(), c.Param("id"), c.Param("exportId"))
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.Header("Content-Disposition", "attachment; filename=task-report.csv")
		c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
	})
	group.POST("", func(c *gin.Context) {
		var request monitoring.TaskReportRequest
		if !protocol.DecodeLimited(c, &request, 8<<10) {
			return
		}
		out, err := service(c).Create(c.Request.Context(), c.GetHeader("Idempotency-Key"), request)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusCreated, out)
	})
	group.GET("/:id", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "offset", "limit")
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		offset, limit := 0, 20
		if value := query.Get("offset"); value != "" {
			offset, err = strconv.Atoi(value)
			if err != nil {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
		}
		if value := query.Get("limit"); value != "" {
			limit, err = strconv.Atoi(value)
			if err != nil {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
		}
		out, err := service(c).Read(c.Request.Context(), c.Param("id"), offset, limit)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

func taskReportError(c *gin.Context, err error) {
	if errors.Is(err, monitoring.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) {
		protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	protocol.IdentityError(c, err)
}
