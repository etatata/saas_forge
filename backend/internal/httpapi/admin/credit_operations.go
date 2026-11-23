package admin

import (
	"errors"
	"strconv"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/ops"
	"github.com/gin-gonic/gin"
)

func creditError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ops.ErrUnavailable), errors.Is(err, billing.ErrUnavailable):
		protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
	case errors.Is(err, ops.ErrCreditSourceUnavailable):
		protocol.PublicError(c, 409, "CREDIT_SOURCE_UNAVAILABLE", "credits.sourceUnavailable")
	case errors.Is(err, billing.ErrInsufficientCredits):
		protocol.PublicError(c, 409, "INSUFFICIENT_CREDITS", "credits.insufficient")
	default:
		protocol.IdentityError(c, err)
	}
}
func RegisterCreditOperations(r *gin.Engine, auth *identity.Service, service *ops.Service, queries func(identity.Session) *ops.CreditQueries) {
	g := r.Group("/api/v1/admin", middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	g.POST("/credit-adjustments", func(c *gin.Context) {
		var in ops.CreditInput
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := service.AdjustCredits(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), in)
		if err != nil {
			creditError(c, err)
			return
		}
		c.JSON(200, out)
	})
	for _, source := range []bool{false, true} {
		path := "/credit-adjustments"
		if source {
			path += "/available-sources"
		}
		g.GET(path, func(c *gin.Context) {
			limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
			if err != nil {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			if queries == nil {
				creditError(c, ops.ErrUnavailable)
				return
			}
			q := queries(middleware.SessionFrom(c, "adminSession"))
			if source {
				out, err := q.ListSources(c.Request.Context(), c.Query("workspaceId"), c.Query("cursor"), limit)
				if err != nil {
					creditError(c, err)
					return
				}
				c.JSON(200, out)
			} else {
				out, err := q.ListHistory(c.Request.Context(), c.Query("workspaceId"), c.Query("cursor"), limit)
				if err != nil {
					creditError(c, err)
					return
				}
				c.JSON(200, out)
			}
		})
	}
}
