package admin

import (
	"context"
	"errors"
	"net/http"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

type WorkReviewFileRequest struct {
	FileID        string `json:"fileId"`
	FileVersionID string `json:"fileVersionId"`
	SHA256        string `json:"sha256"`
}

type WorkDecisionRequest struct {
	File             WorkReviewFileRequest           `json:"file"`
	OutputResultID   string                          `json:"outputResultId"`
	Stream           string                          `json:"stream"`
	State            string                          `json:"state"`
	ReasonCode       string                          `json:"reasonCode"`
	ExpectedRevision string                          `json:"expectedRevision"`
	Inspection       *WorkInspectionReferenceRequest `json:"inspection,omitempty"`
}

type WorkInspectionReferenceRequest struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

type WorkInspectionRequest struct {
	File           WorkReviewFileRequest       `json:"file"`
	OutputResultID string                      `json:"outputResultId"`
	StartMS        *int64                      `json:"startMs"`
	EndMS          *int64                      `json:"endMs"`
	Checks         WorkInspectionChecksRequest `json:"checks"`
}

type WorkInspectionChecksRequest struct {
	Product     string `json:"product"`
	Captions    string `json:"captions"`
	Sync        string `json:"sync"`
	Composition string `json:"composition"`
	Sound       string `json:"sound"`
	Style       string `json:"style"`
}

type WorkAppealRepairRequest struct {
	AppealID       string                `json:"appealId"`
	QualityEventID string                `json:"qualityEventId"`
	File           WorkReviewFileRequest `json:"file"`
}

type WorkReviewActions struct {
	Read             func(context.Context, identity.Session, string, string) (any, error)
	Decide           func(context.Context, identity.Session, string, string, string, WorkDecisionRequest) (any, error)
	RegisterRepair   func(context.Context, identity.Session, string, string, string, WorkAppealRepairRequest) (any, error)
	ReadRepair       func(context.Context, identity.Session, string, string, string) (any, error)
	ReadInspections  func(context.Context, identity.Session, string, string) (any, error)
	RecordInspection func(context.Context, identity.Session, string, string, string, WorkInspectionRequest) (any, error)
	Unavailable      error
}

func RegisterWorkReview(r *gin.Engine, auth *identity.Service, reviews WorkReviewActions) {
	g := r.Group("/api/v1/admin/workspaces/:id/works/:workVersion",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	g.GET("", func(c *gin.Context) {
		out, err := reviews.Read(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"))
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
	g.POST("/decisions", func(c *gin.Context) {
		var in WorkDecisionRequest
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		out, err := reviews.Decide(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"), c.GetHeader("Idempotency-Key"), in)
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
	g.POST("/appeal-repairs", func(c *gin.Context) {
		var in WorkAppealRepairRequest
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		out, err := reviews.RegisterRepair(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"), c.GetHeader("Idempotency-Key"), in)
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
	g.GET("/appeal-repairs/:authorization", func(c *gin.Context) {
		out, err := reviews.ReadRepair(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"), c.Param("authorization"))
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
	g.GET("/inspections", func(c *gin.Context) {
		out, err := reviews.ReadInspections(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"))
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
	g.POST("/inspections", func(c *gin.Context) {
		var in WorkInspectionRequest
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		if in.StartMS == nil || in.EndMS == nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := reviews.RecordInspection(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), c.Param("id"), c.Param("workVersion"), c.GetHeader("Idempotency-Key"), in)
		writeAdminWorkResult(c, out, err, reviews.Unavailable)
	})
}

func writeAdminWorkResult(c *gin.Context, result any, err, unavailable error) {
	if err != nil && errors.Is(err, unavailable) {
		protocol.PublicError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	if err != nil {
		protocol.IdentityError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
