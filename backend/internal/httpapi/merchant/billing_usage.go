package merchant

import (
	"errors"
	"net/http"
	"strconv"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func RegisterBillingUsage(router *gin.Engine, auth *identity.Service, service *application.MerchantUsage) {
	group := router.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	group.GET("/:wid/billing/usage", func(request *gin.Context) {
		request.Header("Cache-Control", "no-store")
		limit, err := strconv.Atoi(request.DefaultQuery("limit", "20"))
		if err != nil {
			protocol.IdentityError(request, identity.ErrInvalid)
			return
		}
		page, err := service.Read(request.Request.Context(), workspaceSession(request), request.Param("wid"),
			request.Query("fromDate"), request.Query("beforeDate"), request.Query("cursor"), limit)
		if errors.Is(err, billing.ErrUnavailable) {
			protocol.PublicError(request, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		if err != nil {
			protocol.IdentityError(request, err)
			return
		}
		request.JSON(http.StatusOK, page)
	})
}
