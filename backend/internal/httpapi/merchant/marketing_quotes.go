package merchant

import (
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

type marketingRegenerationInput struct {
	Kind     string `json:"kind"`
	OutputID string `json:"outputId"`
}

func RegisterMarketingQuotes(r *gin.Engine, auth *identity.Service, s *application.Service) {
	g := r.Group("/api/v1/workspaces", middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	g.GET("/:wid/projects/:project/wait-recoveries", func(c *gin.Context) {
		if len(c.Request.URL.RawQuery) > 128 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(query) > 1 || len(query) == 1 && (len(query["after"]) != 1 || query.Get("after") == "") {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := s.ListProjectTaskWaitRecoveries(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), query.Get("after"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	path := "/:wid/projects/:project/marketing-requests/:task"
	r.GET("/api/v1/workspaces"+path+"/status",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Merchant), middleware.RequireSession(auth, identity.Merchant, "merchantSession"),
		func(c *gin.Context) {
			if c.Request.URL.RawQuery != "" {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			out, err := s.ReadMarketingTaskStatus(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"))
			if err != nil {
				productionFailure(c, err)
				return
			}
			c.JSON(http.StatusOK, out)
		})
	g.GET(path+"/stage-preview", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		out, err := s.ReadMarketingStagePreview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.GET(path+"/stage-preview/keyframes/:output", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		raw, err := s.ReadMarketingPreviewKeyframe(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), c.Param("output"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.Data(http.StatusOK, "image/png", raw)
	})
	g.POST(path+"/stage-preview/regenerations", func(c *gin.Context) {
		var in marketingRegenerationInput
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := s.RegenerateMarketingPreview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), in.Kind, in.OutputID, c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusAccepted, out)
	})
	g.POST(path+"/stage-preview/regeneration-quotes", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var in marketingRegenerationInput
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		quote, err := s.QuoteMarketingPreviewRegeneration(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), in.Kind, in.OutputID, c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"quoteId": quote.ID, "maxCredits": strconv.FormatInt(quote.MaxCredits, 10), "expiresAt": quote.ExpiresAt, "status": quote.Status})
	})
	g.POST(path+"/stage-preview/regeneration-quotes/:quote/confirm", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var in struct{}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := s.ConfirmMarketingPreviewRegeneration(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), c.Param("quote"), c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusAccepted, out)
	})
	g.GET(path+"/quote-summary", func(c *gin.Context) {
		out, err := s.MarketingQuoteSummary(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.POST(path+"/total-quotes", func(c *gin.Context) {
		var in struct {
			SummaryDigest string `json:"summaryDigest"`
		}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		if _, err := hex.DecodeString(in.SummaryDigest); err != nil || len(in.SummaryDigest) != 64 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := s.CreateMarketingTotalQuote(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), in.SummaryDigest, c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.POST(path+"/total-quotes/:quote/confirm", func(c *gin.Context) {
		var in struct{}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		err := s.ConfirmMarketingTotalQuote(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), c.Param("quote"), c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(202, gin.H{"videoTaskId": c.Param("task"), "quoteId": c.Param("quote"), "status": "accepted"})
	})
	g.GET(path+"/wait-recovery", func(c *gin.Context) {
		out, err := s.ReadTaskWaitRecoveryOffer(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.POST(path+"/wait-recovery-quotes", func(c *gin.Context) {
		var in struct {
			ExpiryEventID      string `json:"expiryEventId"`
			ProjectRevision    string `json:"projectRevision"`
			StoryboardRevision string `json:"storyboardRevision"`
		}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		quote, err := s.CreateTaskWaitRecoveryQuote(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), in.ExpiryEventID, in.ProjectRevision, in.StoryboardRevision, c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"quoteId": quote.ID, "maxCredits": strconv.FormatInt(quote.MaxCredits, 10), "expiresAt": quote.ExpiresAt, "status": quote.Status})
	})
	g.POST(path+"/wait-recovery-quotes/:quote/confirm", func(c *gin.Context) {
		var in struct{}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		out, err := s.ConfirmTaskWaitRecoveryQuote(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("task"), c.Param("quote"), c.GetHeader("Idempotency-Key"))
		if err != nil {
			productionFailure(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"videoTaskId": out.TaskID, "quoteId": c.Param("quote"), "status": "accepted"})
	})
}
