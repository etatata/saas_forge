package application

import (
	"context"
	"database/sql"
	"strconv"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
)

const (
	WorkManualReviewPolicy = "work-manual-review-v1"
	WorkQualityPolicy      = "work-commercial-quality-v1"
)

type AdminWorkReview struct {
	Review          WorkReviewVersion `json:"review"`
	OutputResultID  string            `json:"outputResultId,omitempty"`
	ManualRevision  string            `json:"manualRevision"`
	QualityRevision string            `json:"qualityRevision"`
	QualityEventID  string            `json:"qualityEventId,omitempty"`
}

type AdminWorkDecisionInput struct {
	File             WorkReviewFile           `json:"file"`
	OutputResultID   string                   `json:"outputResultId"`
	Stream           string                   `json:"stream"`
	State            string                   `json:"state"`
	ReasonCode       string                   `json:"reasonCode"`
	ExpectedRevision string                   `json:"expectedRevision"`
	Inspection       *WorkInspectionReference `json:"inspection,omitempty"`
	ActionID         string                   `json:"-"`
}

type AdminWorkDecisionReceipt struct {
	ID       string `json:"id"`
	Stream   string `json:"stream"`
	State    string `json:"state"`
	Revision string `json:"revision"`
}

func (a *WorkAssessments) ReadAdminWorkReview(ctx context.Context, session identity.Session, wid, version string) (AdminWorkReview, error) {
	if !resourceIDForOutcome(wid, version) {
		return AdminWorkReview{}, identity.ErrInvalid
	}
	var appeal *WorkAppealReceipt
	axes, err := a.readAdminAxes(ctx, session, wid, version, func(tx *sql.Tx, axes media.VersionAxes) error {
		if axes.Output == nil {
			return nil
		}
		var err error
		appeal, err = latestWorkAppealReceipt(ctx, tx, wid, version)
		return err
	})
	if err != nil {
		return AdminWorkReview{}, err
	}
	out := AdminWorkReview{
		Review:          workReviewFromAxes(axes),
		ManualRevision:  strconv.FormatInt(axes.Review.Manual.Revision, 10),
		QualityRevision: strconv.FormatInt(axes.Quality.Revision, 10),
		QualityEventID:  axes.Quality.EventID,
	}
	out.Review.LatestAppeal = appeal
	if axes.Output != nil {
		out.OutputResultID = axes.Output.ResultID
	}
	return out, nil
}

func (a *WorkAssessments) SubmitAdminWorkDecision(ctx context.Context, session identity.Session, wid, version string, in AdminWorkDecisionInput) (AdminWorkDecisionReceipt, error) {
	revision, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
	if err != nil || revision < 0 || strconv.FormatInt(revision, 10) != in.ExpectedRevision ||
		!resourceIDForOutcome(wid, version, in.ActionID, in.OutputResultID, in.File.FileID, in.File.FileVersionID) ||
		!workReviewDigest.MatchString(in.File.SHA256) {
		return AdminWorkDecisionReceipt{}, identity.ErrInvalid
	}
	if in.Inspection != nil && (in.Stream != media.QualityStream || !resourceIDForOutcome(in.Inspection.ID) || !workReviewDigest.MatchString(in.Inspection.Digest)) {
		return AdminWorkDecisionReceipt{}, identity.ErrInvalid
	}
	event, err := a.recordAdminDecision(ctx, session, wid, media.AssessmentInput{
		ActionID: in.ActionID, WorkVersionID: version, FileID: in.File.FileID, FileVersionID: in.File.FileVersionID,
		FileSHA256: in.File.SHA256, EvidenceID: in.OutputResultID, Stream: in.Stream,
		State: in.State, ReasonCode: in.ReasonCode, ExpectedRevision: revision,
	}, in.Inspection, true)
	if err != nil {
		return AdminWorkDecisionReceipt{}, err
	}
	return AdminWorkDecisionReceipt{ID: event.ID, Stream: event.Input.Stream, State: event.Input.State, Revision: strconv.FormatInt(event.Revision, 10)}, nil
}
