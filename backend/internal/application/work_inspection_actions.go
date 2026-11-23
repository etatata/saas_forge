package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediaperms "dianying.local/backend/internal/media/permissions"
	mediastore "dianying.local/backend/internal/media/store"
)

type WorkInspectionRecordInput struct {
	File           WorkReviewFile       `json:"file"`
	OutputResultID string               `json:"outputResultId"`
	StartMS        int64                `json:"startMs"`
	EndMS          int64                `json:"endMs"`
	Checks         WorkInspectionChecks `json:"checks"`
	ActionID       string               `json:"-"`
}

type WorkInspectionReference struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}

func (a *WorkAssessments) RecordWorkInspection(ctx context.Context, session identity.Session, wid, version string, in WorkInspectionRecordInput) (WorkInspectionReport, error) {
	if a == nil || a.transactions == nil || a.config.QualityPolicyRef == "" {
		return WorkInspectionReport{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, version, in.OutputResultID, in.ActionID, in.File.FileID, in.File.FileVersionID) || !workReviewDigest.MatchString(in.File.SHA256) {
		return WorkInspectionReport{}, kernel.ErrInvalid
	}
	var out WorkInspectionReport
	err := a.transactions.WithAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, actor string) error {
		store := mediastore.New(tx)
		target, err := assessmentTarget(ctx, tx, wid, media.AssessmentInput{WorkVersionID: version, FileID: in.File.FileID, FileVersionID: in.File.FileVersionID, FileSHA256: in.File.SHA256})
		if err != nil {
			return err
		}
		if target.Output.ResultID != in.OutputResultID {
			return kernel.ErrConflict
		}
		axes, err := media.ReadVersionAxesTx(ctx, store, wid, version)
		if err != nil {
			return err
		}
		source, _, _, err := workInspectionSourceTx(ctx, tx, axes, a.config.QualityPolicyRef)
		if err != nil {
			return err
		}
		if source.ProfileDigest == "" {
			return kernel.ErrConflict
		}
		report, err := media.AppendWorkInspectionTx(ctx, store, wid, media.AssessmentActor{Domain: "admin", ID: actor}, in.ActionID, source, in.StartMS, in.EndMS, media.InspectionChecks(in.Checks))
		if err != nil {
			return err
		}
		out = workInspectionReport(report)
		return a.transactions.RevalidateAdminTx(ctx, tx, session, mediaperms.ContentReview)
	})
	if err != nil {
		return WorkInspectionReport{}, err
	}
	return out, nil
}

func recordInspectedAdminDecision(ctx context.Context, tx *sql.Tx, wid string, actor media.AssessmentActor, policy string, in media.AssessmentInput, inspection *WorkInspectionReference) (media.AssessmentEvent, error) {
	store := mediastore.New(tx)
	target, err := assessmentTarget(ctx, tx, wid, in)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	if inspection == nil {
		old, found, err := store.FindAssessmentAction(ctx, wid, actor, in.ActionID)
		if err != nil {
			return media.AssessmentEvent{}, err
		}
		if found {
			linked, err := store.WorkInspectionForAssessment(ctx, wid, old.ID)
			if err != nil {
				return media.AssessmentEvent{}, err
			}
			if linked == "" {
				// Revalidate the exact pre-inspection action through its original proof.
				return recordHumanAssessment(ctx, tx, wid, actor, policy, in, target)
			}
		}
	}
	axes, err := media.ReadVersionAxesTx(ctx, store, wid, in.WorkVersionID)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	source, _, _, err := workInspectionSourceTx(ctx, tx, axes, policy)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	if source.DurationMS == 0 {
		return media.AssessmentEvent{}, kernel.ErrConflict
	}
	if source.ProfileDigest == "" && inspection == nil {
		return recordHumanAssessment(ctx, tx, wid, actor, policy, in, target)
	}
	if source.ProfileDigest == "" || inspection == nil {
		return media.AssessmentEvent{}, kernel.ErrConflict
	}
	return media.RecordInspectedQualityTx(ctx, store, wid, actor, in, source, inspection.ID, inspection.Digest)
}
