package application

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"time"

	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
)

const merchantWorkAcceptancePolicy = "merchant-work-acceptance-v1"

var workReviewDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

type WorkAcceptanceInput struct {
	WorkReviewFile   `json:"file"`
	ActionID         string `json:"-"`
	ExpectedRevision string `json:"expectedRevision"`
}

type WorkAcceptanceReceipt struct {
	ID            string `json:"id"`
	WorkVersionID string `json:"workVersionId"`
	Revision      string `json:"revision"`
	State         string `json:"state"`
}

type WorkAppealInput struct {
	WorkReviewFile `json:"file"`
	ActionID       string `json:"-"`
	ReasonCode     string `json:"reasonCode"`
}

type WorkAppealReceipt struct {
	ID            string    `json:"id"`
	WorkVersionID string    `json:"workVersionId"`
	ReasonCode    string    `json:"reasonCode"`
	Status        string    `json:"status"`
	SubmittedAt   time.Time `json:"submittedAt"`
}

func workAppealReceipt(appeal ops.WorkQualityAppeal) WorkAppealReceipt {
	return WorkAppealReceipt{
		ID: appeal.ID, WorkVersionID: appeal.WorkVersionID, ReasonCode: appeal.ReasonCode,
		Status: "submitted", SubmittedAt: appeal.SubmittedAt,
	}
}

func latestWorkAppealReceipt(ctx context.Context, tx *sql.Tx, wid, version string) (*WorkAppealReceipt, error) {
	appeal, found, err := opsstore.New(tx).FindLatestWorkQualityAppeal(ctx, wid, version)
	if err != nil || !found {
		return nil, err
	}
	receipt := workAppealReceipt(appeal)
	return &receipt, nil
}

func (s *Service) AcceptWorkVersion(ctx context.Context, session identity.Session, wid, project, version string, in WorkAcceptanceInput) (WorkAcceptanceReceipt, error) {
	revision, err := strconv.ParseInt(in.ExpectedRevision, 10, 64)
	if err != nil || revision < 0 || strconv.FormatInt(revision, 10) != in.ExpectedRevision {
		return WorkAcceptanceReceipt{}, identity.ErrInvalid
	}
	var out WorkAcceptanceReceipt
	err = s.withWorkReviewAction(ctx, session, wid, project, version, in.ActionID, in.WorkReviewFile, func(tx *sql.Tx, target media.WorkVersionView, assessment media.AssessmentInput) error {
		assessment.Stream = media.AcceptanceStream
		assessment.State = "accepted"
		assessment.ReasonCode = "EXPLICIT_ACCEPTANCE"
		assessment.ExpectedRevision = revision
		assessment.EvidenceID = target.Output.ResultID
		event, err := recordHumanAssessment(ctx, tx, wid, media.AssessmentActor{Domain: "merchant", ID: session.UserID}, merchantWorkAcceptancePolicy, assessment, target)
		if err == nil {
			out = WorkAcceptanceReceipt{ID: event.ID, WorkVersionID: version, Revision: strconv.FormatInt(event.Revision, 10), State: event.Input.State}
		}
		return err
	})
	if err != nil {
		return WorkAcceptanceReceipt{}, err
	}
	return out, nil
}

func (s *Service) OpenWorkAppeal(ctx context.Context, session identity.Session, wid, project, version string, in WorkAppealInput) (WorkAppealReceipt, error) {
	if !media.IsObjectiveAssessmentReason(in.ReasonCode) {
		return WorkAppealReceipt{}, identity.ErrInvalid
	}
	var out WorkAppealReceipt
	err := s.withWorkReviewAction(ctx, session, wid, project, version, in.ActionID, in.WorkReviewFile, func(tx *sql.Tx, _ media.WorkVersionView, file media.AssessmentInput) error {
		appeal, err := ops.SubmitWorkQualityAppealTx(ctx, opsstore.New(tx), ops.WorkQualityAppealInput{
			WorkspaceID: wid, ActorID: session.UserID, ActionID: in.ActionID, ReasonCode: in.ReasonCode,
			WorkVersionID: version, FileID: file.FileID, FileVersionID: file.FileVersionID, FileSHA256: file.FileSHA256,
		})
		if err == nil {
			out = workAppealReceipt(appeal)
		}
		return err
	})
	if err != nil {
		return WorkAppealReceipt{}, err
	}
	return out, nil
}

func (s *Service) withWorkReviewAction(ctx context.Context, session identity.Session, wid, project, version, action string, file WorkReviewFile, record func(*sql.Tx, media.WorkVersionView, media.AssessmentInput) error) error {
	if s == nil || s.transactions == nil || s.creation == nil {
		return media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, version, action, file.FileID, file.FileVersionID) || !workReviewDigest.MatchString(file.SHA256) {
		return identity.ErrInvalid
	}
	return s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, s.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		assessment := media.AssessmentInput{ActionID: action, WorkVersionID: version, FileID: file.FileID, FileVersionID: file.FileVersionID, FileSHA256: file.SHA256}
		target, err := assessmentTarget(ctx, tx, wid, assessment)
		if err != nil {
			return err
		}
		if target.Version.ProjectID != project {
			return identity.ErrNotFound
		}
		if err = record(tx, target, assessment); err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
}
