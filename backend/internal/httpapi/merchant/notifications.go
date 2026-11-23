package merchant

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func RegisterNotifications(router *gin.Engine, auth *identity.Service, inbox *application.MerchantNotifications) {
	group := router.Group("/api/v1/workspaces/:wid/notifications",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Merchant),
		middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	group.GET("", func(c *gin.Context) {
		cursor, limit, err := notificationQuery(c.Request.URL.RawQuery)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		page, err := inbox.List(c.Request.Context(), workspaceSession(c), c.Param("wid"), cursor, limit)
		if err != nil {
			notificationFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, page)
	})
	group.POST("/:notification/read", func(c *gin.Context) {
		if c.Request.ContentLength != 0 || c.Request.URL.RawQuery != "" {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		at, err := inbox.MarkRead(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("notification"))
		if err != nil {
			notificationFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"readAt": at})
	})
}

func notificationQuery(raw string) (string, int, error) {
	if len(raw) > 2048 {
		return "", 0, identity.ErrInvalid
	}
	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", 0, identity.ErrInvalid
	}
	for key, values := range query {
		if (key != "cursor" && key != "limit") || len(values) != 1 || values[0] == "" {
			return "", 0, identity.ErrInvalid
		}
	}
	limit := 20
	if value := query.Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || strconv.Itoa(limit) != value {
			return "", 0, identity.ErrInvalid
		}
	}
	return query.Get("cursor"), limit, nil
}

func notificationFailure(c *gin.Context, err error) {
	if errors.Is(err, application.ErrNotificationUnavailable) {
		protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	protocol.IdentityError(c, err)
}
