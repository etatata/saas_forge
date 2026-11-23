package merchant

import (
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
)

func RegisterStoryboardProduction(r *gin.Engine, auth *identity.Service, s *application.Service) {
	if s == nil {
		return
	}
	g := r.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	g.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if s == nil {
			protocol.PublicError(c, 503, "STORYBOARD_UNAVAILABLE", "storyboard.unavailable")
			c.Abort()
		}
	})
	path := "/:wid/projects/:project/storyboard"
	g.GET(path+"/document/versions/:revision/audio/:track/preview", func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		raw, err := s.ReadStoryboardUploadedAudio(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("revision"), c.Param("track"))
		if err != nil {
			storyboardFailure(c, err)
			return
		}
		c.Data(http.StatusOK, "audio/wav", raw)
	})
	g.POST(path+"/native-video-plan", func(c *gin.Context) {
		var in struct {
			VideoTaskID             string `json:"videoTaskId"`
			ExpectedRevision        string `json:"expectedRevision"`
			ExpectedProjectRevision string `json:"expectedProjectRevision"`
		}
		if !protocol.DecodeLimited(c, &in, 8<<10) {
			return
		}
		out, e := s.PreviewNativeVideoPlan(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), application.StoryboardProductionInput{VideoTaskID: in.VideoTaskID, ExpectedRevision: in.ExpectedRevision, ExpectedProjectRevision: in.ExpectedProjectRevision})
		if e != nil {
			productionFailure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.GET(path+"/production/:task/:revision", func(c *gin.Context) {
		out, err := s.ReadStoryboardProductionStatus(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), c.Param("revision"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.GET(path+"/budgets", func(c *gin.Context) {
		items, e := s.ListStoryboardBudgets(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if e != nil {
			storyboardFailure(c, e)
			return
		}
		c.JSON(200, gin.H{"items": items})
	})
	decode := func(c *gin.Context) (application.StoryboardProductionInput, bool) {
		var input struct {
			VideoTaskID             string `json:"videoTaskId"`
			ExpectedRevision        string `json:"expectedRevision"`
			ExpectedProjectRevision string `json:"expectedProjectRevision"`
			QuoteID                 string `json:"quoteId"`
		}
		if !protocol.DecodeLimited(c, &input, 8<<10) {
			return application.StoryboardProductionInput{}, false
		}
		return application.StoryboardProductionInput{VideoTaskID: input.VideoTaskID, ExpectedRevision: input.ExpectedRevision, ExpectedProjectRevision: input.ExpectedProjectRevision, QuoteID: input.QuoteID, Key: c.GetHeader("Idempotency-Key")}, true
	}
	g.POST(path+"/budget-quotes", func(c *gin.Context) {
		in, ok := decode(c)
		if !ok {
			return
		}
		out, e := s.PrepareStoryboardBudgetQuote(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		if e != nil {
			productionFailure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.POST(path+"/production", func(c *gin.Context) {
		in, ok := decode(c)
		if !ok {
			return
		}
		out, e := s.ReleaseStoryboardProduction(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		if e != nil {
			productionFailure(c, e)
			return
		}
		c.JSON(202, out)
	})
}
func productionFailure(c *gin.Context, e error) {
	switch {
	case errors.Is(e, application.ErrMarketingPreviewNotReady):
		protocol.PublicError(c, 409, "MARKETING_PREVIEW_NOT_READY", "storyboard.marketingPreviewNotReady")
	case errors.Is(e, creation.ErrNoCompleteSampleShot):
		protocol.PublicError(c, 409, "SAMPLE_WINDOW_NO_COMPLETE_SHOT", "storyboard.sampleWindowNoCompleteShot")
	case errors.Is(e, application.ErrMarketingPlanLimit):
		protocol.PublicError(c, 409, "MARKETING_PLAN_LIMIT", "billing.marketingPlanLimit")
	case errors.Is(e, billing.ErrAdditionalQuoteRequired):
		protocol.PublicError(c, 409, "ADDITIONAL_QUOTE_REQUIRED", "billing.additionalQuoteRequired")
	case errors.Is(e, billing.ErrMemberFeeLimit):
		protocol.PublicError(c, 409, "MEMBER_FEE_LIMIT", "billing.memberFeeLimit")
	case errors.Is(e, billing.ErrInsufficientCredits):
		protocol.PublicError(c, 409, "INSUFFICIENT_CREDITS", "billing.insufficientCredits")
	case errors.Is(e, billing.ErrQuoteExpired):
		protocol.PublicError(c, 409, "QUOTE_EXPIRED", "billing.quoteExpired")
	default:
		storyboardFailure(c, e)
	}
}
