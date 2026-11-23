package merchant

import (
	"encoding/json"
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

func RegisterMemberFeeSettings(r *gin.Engine, auth *identity.Service, service *application.MemberFeeSettings) {
	group := r.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant),
		middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	const path = "/:wid/members/:uid/fee-limits"
	group.GET(path, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		view, err := service.Read(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("uid"))
		if err != nil {
			memberFeeSettingsFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, view)
	})
	group.PUT(path, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var in struct {
			Revision       string          `json:"expectedRevision"`
			MemberRevision string          `json:"expectedMemberRevision"`
			Single         json.RawMessage `json:"single"`
			Monthly        json.RawMessage `json:"monthly"`
			Reason         string          `json:"reason"`
		}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		revision, revisionOK := memberFeeInteger(&in.Revision)
		single, singleOK := memberFeeNullableInteger(in.Single)
		monthly, monthlyOK := memberFeeNullableInteger(in.Monthly)
		if !revisionOK || !singleOK || !monthlyOK {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		view, err := service.Save(c.Request.Context(), workspaceSession(c), billing.MemberFeeLimitCommand{
			WorkspaceID: c.Param("wid"), UserID: c.Param("uid"), ExpectedRevision: *revision,
			ExpectedMemberRevision: in.MemberRevision, Single: single, Monthly: monthly,
			ActionID: c.GetHeader("Idempotency-Key"), Reason: in.Reason,
		})
		if err != nil {
			memberFeeSettingsFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, view)
	})
}

func memberFeeSettingsFailure(c *gin.Context, err error) {
	if errors.Is(err, billing.ErrUnavailable) {
		protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	protocol.IdentityError(c, err)
}

func memberFeeInteger(raw *string) (*int64, bool) {
	if raw == nil {
		return nil, true
	}
	value, err := strconv.ParseInt(*raw, 10, 64)
	return &value, err == nil && value >= 0 && strconv.FormatInt(value, 10) == *raw
}

func memberFeeNullableInteger(raw json.RawMessage) (*int64, bool) {
	var value *string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return nil, false
	}
	return memberFeeInteger(value)
}
