package admin

import (
	"errors"
	"net/http"
	"strconv"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/ops"
	"github.com/gin-gonic/gin"
)

func RegisterTickets(r *gin.Engine, auth *identity.Service, service *ops.Tickets) {
	g := r.Group("/api/v1/admin/tickets", func(c *gin.Context) { c.Header("Cache-Control", "no-store") },
		middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	g.GET("", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "workspaceId", "taskId", "limit")
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		limit := 20
		if query.Has("limit") {
			limit, err = strconv.Atoi(query.Get("limit"))
			if err != nil {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
		}
		out, err := service.List(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), query.Get("workspaceId"), query.Get("taskId"), limit)
		if err != nil {
			ticketError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": out})
	})
	g.POST("", func(c *gin.Context) {
		var in ops.TicketInput
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := service.Create(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.GetHeader("Idempotency-Key"), in)
		if err != nil {
			ticketError(c, err)
			return
		}
		c.JSON(http.StatusCreated, out)
	})
	g.GET("/:ticketId/attributions", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "failureRevision")
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := service.AttributionHistory(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("ticketId"), query.Get("failureRevision"))
		if err != nil {
			ticketError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": out})
	})
	g.POST("/:ticketId/attributions", func(c *gin.Context) {
		var in ops.AttributionInput
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := service.Attribute(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("ticketId"), c.GetHeader("Idempotency-Key"), in)
		if err != nil {
			ticketError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

func ticketError(c *gin.Context, err error) {
	if errors.Is(err, ops.ErrUnavailable) {
		protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	protocol.IdentityError(c, err)
}
