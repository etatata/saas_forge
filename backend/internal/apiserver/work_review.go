package apiserver

import (
	"context"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/httpapi/admin"
	"dianying.local/backend/internal/identity"
)

func adminWorkReviewActions(reviews *application.WorkAssessments, appeals *application.WorkAppealRepairs) admin.WorkReviewActions {
	return admin.WorkReviewActions{
		Unavailable: application.ErrWorkFileUnavailable,
		Read: func(ctx context.Context, session identity.Session, wid, version string) (any, error) {
			return reviews.ReadAdminWorkReview(ctx, session, wid, version)
		},
		Decide: func(ctx context.Context, session identity.Session, wid, version, action string, in admin.WorkDecisionRequest) (any, error) {
			var inspection *application.WorkInspectionReference
			if in.Inspection != nil {
				ref := application.WorkInspectionReference(*in.Inspection)
				inspection = &ref
			}
			return reviews.SubmitAdminWorkDecision(ctx, session, wid, version, application.AdminWorkDecisionInput{
				File:           application.WorkReviewFile{FileID: in.File.FileID, FileVersionID: in.File.FileVersionID, SHA256: in.File.SHA256},
				OutputResultID: in.OutputResultID, ActionID: action, Stream: in.Stream,
				State: in.State, ReasonCode: in.ReasonCode, ExpectedRevision: in.ExpectedRevision, Inspection: inspection,
			})
		},
		RegisterRepair: func(ctx context.Context, session identity.Session, wid, version, action string, in admin.WorkAppealRepairRequest) (any, error) {
			return appeals.Register(ctx, session, wid, version, application.WorkAppealRepairInput{
				AppealID: in.AppealID, QualityEventID: in.QualityEventID, ActionID: action,
				File: application.WorkReviewFile{FileID: in.File.FileID, FileVersionID: in.File.FileVersionID, SHA256: in.File.SHA256},
			})
		},
		ReadRepair: func(ctx context.Context, session identity.Session, wid, version, authorization string) (any, error) {
			return appeals.Read(ctx, session, wid, version, authorization)
		},
		ReadInspections: func(ctx context.Context, session identity.Session, wid, version string) (any, error) {
			return reviews.ReadAdminInspections(ctx, session, wid, version)
		},
		RecordInspection: func(ctx context.Context, session identity.Session, wid, version, action string, in admin.WorkInspectionRequest) (any, error) {
			return reviews.RecordWorkInspection(ctx, session, wid, version, application.WorkInspectionRecordInput{
				File: application.WorkReviewFile(in.File), OutputResultID: in.OutputResultID, ActionID: action,
				StartMS: *in.StartMS, EndMS: *in.EndMS, Checks: application.WorkInspectionChecks(in.Checks),
			})
		},
	}
}
