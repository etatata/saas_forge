package merchant

import (
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

func RegisterMarketingRequests(router *gin.Engine, auth *identity.Service, service *application.Service) {
	group := router.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	group.POST("/:wid/projects/:project/marketing-requests", func(request *gin.Context) {
		request.Header("Cache-Control", "no-store")
		if service == nil {
			protocol.PublicError(request, 503, "STORYBOARD_UNAVAILABLE", "storyboard.unavailable")
			return
		}
		var input struct {
			DraftID       string `json:"draftId"`
			Revision      string `json:"revision"`
			LicenseRegion string `json:"licenseRegion"`
		}
		if !protocol.DecodeLimited(request, &input, 4096) {
			return
		}
		admitted, err := service.SubmitMarketingInput(request.Request.Context(), workspaceSession(request), request.Param("wid"), creation.AdmissionInput{LicenseRegion: input.LicenseRegion, ProjectRef: request.Param("project"), DraftID: input.DraftID, Revision: input.Revision, Key: request.GetHeader("Idempotency-Key")})
		if err != nil {
			storyboardFailure(request, err)
			return
		}
		request.JSON(202, admitted)
	})
}
