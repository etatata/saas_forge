package application

import (
	"context"
	"database/sql"

	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediaperms "dianying.local/backend/internal/media/permissions"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// AssessmentVerifier validates already captured evidence for the exact file,
// frozen spec, outcome and revision. It must not perform network or media I/O
// while holding this transaction. No verifier is installed by default.
type AssessmentVerifier func(context.Context, *sql.Tx, media.WorkVersionView, media.AssessmentInput) (media.AssessmentEvidence, error)
type AssessmentTransactions interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
	RevalidateAdminTx(context.Context, *sql.Tx, identity.Session, string) error
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}
type WorkAssessmentConfig struct {
	ProducerRef, ManualPolicyRef, QualityPolicyRef, AcceptancePolicyRef string
	VerifyTechnical, VerifyMachineReview                                AssessmentVerifier
}

// WorkAssessments grants neither file bytes nor delivery rights, and does not
// update task status, settlement or refunds.
type WorkAssessments struct {
	transactions AssessmentTransactions
	projects     *Service
	config       WorkAssessmentConfig
}

func NewWorkAssessments(tx AssessmentTransactions, projects *Service, cfg WorkAssessmentConfig) *WorkAssessments {
	return &WorkAssessments{transactions: tx, projects: projects, config: cfg}
}
func assessmentTarget(ctx context.Context, tx *sql.Tx, wid string, in media.AssessmentInput) (media.WorkVersionView, error) {
	s := mediastore.New(tx)
	v, err := s.LockWorkVersion(ctx, wid, in.WorkVersionID)
	if err != nil {
		return media.WorkVersionView{}, err
	}
	o, found, err := s.FindWorkOutput(ctx, wid, in.WorkVersionID)
	if err != nil {
		return media.WorkVersionView{}, err
	}
	if !found || o.File.FileID != in.FileID || o.File.VersionID != in.FileVersionID || o.File.SHA256 != in.FileSHA256 {
		return media.WorkVersionView{}, identity.ErrConflict
	}
	return media.WorkVersionView{Version: v, Output: &o}, nil
}
func (a *WorkAssessments) RecordTechnicalTx(ctx context.Context, tx *sql.Tx, r workflow.JobResult, in media.AssessmentInput) (media.AssessmentEvent, error) {
	if a == nil || tx == nil || a.config.VerifyTechnical == nil || a.config.ProducerRef == "" {
		return media.AssessmentEvent{}, media.ErrUnavailable
	}
	if in.Stream != media.TechnicalStream || in.State != r.Status {
		return media.AssessmentEvent{}, identity.ErrInvalid
	}
	pub, err := workflow.PublishingCompositionResultTx(ctx, workflowstore.New(tx), r)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	target, err := assessmentTarget(ctx, tx, r.WorkspaceID, in)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	v := target.Version
	if v.RunID != r.RunID || v.GraphID != pub.Command.GraphID || v.NodeKey != pub.Command.Node.Key {
		return media.AssessmentEvent{}, identity.ErrConflict
	}
	if r.Status == "succeeded" {
		if err := workflow.RequireDAGCheckpointReceiptTx(ctx, workflowstore.New(tx), r.WorkspaceID, r.ID, in.FileSHA256); err != nil {
			return media.AssessmentEvent{}, err
		}
	}
	proof, err := a.config.VerifyTechnical(ctx, tx, target, in)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	if proof.TechnicalResultID != r.ID {
		return media.AssessmentEvent{}, identity.ErrConflict
	}
	return media.RecordAssessmentTx(ctx, mediastore.New(tx), r.WorkspaceID, media.AssessmentActor{Domain: "system", ProducerRef: a.config.ProducerRef}, in, proof)
}
func (a *WorkAssessments) RecordMachineReview(ctx context.Context, wid string, in media.AssessmentInput) (media.AssessmentEvent, error) {
	if a == nil || a.transactions == nil || a.config.VerifyMachineReview == nil || a.config.ProducerRef == "" {
		return media.AssessmentEvent{}, media.ErrUnavailable
	}
	if in.Stream != media.MachineReviewStream {
		return media.AssessmentEvent{}, identity.ErrInvalid
	}
	var out media.AssessmentEvent
	err := a.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		target, err := assessmentTarget(ctx, tx, wid, in)
		if err != nil {
			return err
		}
		proof, err := a.config.VerifyMachineReview(ctx, tx, target, in)
		if err != nil {
			return err
		}
		out, err = media.RecordAssessmentTx(ctx, mediastore.New(tx), wid, media.AssessmentActor{Domain: "system", ProducerRef: a.config.ProducerRef}, in, proof)
		return err
	})
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	return out, nil
}

// RecoverMachineReview resumes a previously submitted local review action.
// The action identity is durable in the assessment event table, so a worker
// restart or callback retry returns the original event without creating a
// second axis revision or outbox entry. This method performs no network or
// media I/O and keeps the provider verifier behind the existing configuration
// boundary.
func (a *WorkAssessments) RecoverMachineReview(ctx context.Context, wid string, in media.AssessmentInput) (media.AssessmentEvent, error) {
	return a.RecordMachineReview(ctx, wid, in)
}
func humanAssessment(ctx context.Context, tx *sql.Tx, wid string, actor media.AssessmentActor, policy string, in media.AssessmentInput) (media.AssessmentEvent, error) {
	if policy == "" {
		return media.AssessmentEvent{}, media.ErrUnavailable
	}
	target, err := assessmentTarget(ctx, tx, wid, in)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	return recordHumanAssessment(ctx, tx, wid, actor, policy, in, target)
}

func recordHumanAssessment(ctx context.Context, tx *sql.Tx, wid string, actor media.AssessmentActor, policy string, in media.AssessmentInput, target media.WorkVersionView) (media.AssessmentEvent, error) {
	// Human evidence identifies the exact output receipt, never an arbitrary URL.
	if in.EvidenceID != target.Output.ResultID {
		return media.AssessmentEvent{}, identity.ErrConflict
	}
	at, err := mediastore.New(tx).DBNow(ctx)
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	proof := media.AssessmentEvidence{WorkVersionID: in.WorkVersionID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256, SpecDigest: target.Version.SpecDigest, Stream: in.Stream, State: in.State, EvidenceID: in.EvidenceID, EvidenceDigest: in.FileSHA256, PolicyRef: policy, ExpectedRevision: in.ExpectedRevision, OccurredAt: at}
	return media.RecordAssessmentTx(ctx, mediastore.New(tx), wid, actor, in, proof)
}
func (a *WorkAssessments) RecordAdminDecision(ctx context.Context, session identity.Session, wid string, in media.AssessmentInput) (media.AssessmentEvent, error) {
	return a.recordAdminDecision(ctx, session, wid, in, nil, false)
}

func (a *WorkAssessments) recordAdminDecision(ctx context.Context, session identity.Session, wid string, in media.AssessmentInput, inspection *WorkInspectionReference, requireInspection bool) (media.AssessmentEvent, error) {
	if a == nil || a.transactions == nil {
		return media.AssessmentEvent{}, media.ErrUnavailable
	}
	policy := a.config.ManualPolicyRef
	if in.Stream == media.QualityStream {
		policy = a.config.QualityPolicyRef
	} else if in.Stream != media.ManualReviewStream {
		return media.AssessmentEvent{}, identity.ErrInvalid
	}
	var out media.AssessmentEvent
	err := a.transactions.WithAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, actor string) error {
		author := media.AssessmentActor{Domain: "admin", ID: actor}
		var err error
		if in.Stream == media.QualityStream && requireInspection {
			out, err = recordInspectedAdminDecision(ctx, tx, wid, author, policy, in, inspection)
		} else {
			out, err = humanAssessment(ctx, tx, wid, author, policy, in)
		}
		if err != nil {
			return err
		}
		return a.transactions.RevalidateAdminTx(ctx, tx, session, mediaperms.ContentReview)
	})
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	return out, nil
}
func (a *WorkAssessments) RecordAcceptance(ctx context.Context, session identity.Session, wid, project string, in media.AssessmentInput) (media.AssessmentEvent, error) {
	if a == nil || a.transactions == nil || a.projects == nil || a.projects.creation == nil {
		return media.AssessmentEvent{}, media.ErrUnavailable
	}
	if in.Stream != media.AcceptanceStream {
		return media.AssessmentEvent{}, identity.ErrInvalid
	}
	var out media.AssessmentEvent
	err := a.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := a.projects.creation.LoadProject(ctx, creationstore.New(tx, a.projects.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		target, err := assessmentTarget(ctx, tx, wid, in)
		if err != nil {
			return err
		}
		if target.Version.ProjectID != project {
			return identity.ErrNotFound
		}
		if a.config.AcceptancePolicyRef == "" {
			return media.ErrUnavailable
		}
		out, err = recordHumanAssessment(ctx, tx, wid, media.AssessmentActor{Domain: "merchant", ID: session.UserID}, a.config.AcceptancePolicyRef, in, target)
		return err
	})
	if err != nil {
		return media.AssessmentEvent{}, err
	}
	return out, nil
}
func (a *WorkAssessments) ReadMerchantAxes(ctx context.Context, session identity.Session, wid, project, id string) (media.VersionAxes, error) {
	if a == nil || a.transactions == nil || a.projects == nil || a.projects.creation == nil {
		return media.VersionAxes{}, media.ErrUnavailable
	}
	var out media.VersionAxes
	err := a.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := a.projects.creation.LoadProject(ctx, creationstore.New(tx, a.projects.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		var err error
		out, err = media.ReadVersionAxesTx(ctx, mediastore.New(tx), wid, id)
		if err != nil {
			return err
		}
		if out.Version.ProjectID != project {
			return identity.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return media.VersionAxes{}, err
	}
	return out, nil
}
func (a *WorkAssessments) ReadAdminAxes(ctx context.Context, session identity.Session, wid, id string) (media.VersionAxes, error) {
	return a.readAdminAxes(ctx, session, wid, id, nil)
}

func (a *WorkAssessments) readAdminAxes(ctx context.Context, session identity.Session, wid, id string, readRelated func(*sql.Tx, media.VersionAxes) error) (media.VersionAxes, error) {
	if a == nil || a.transactions == nil {
		return media.VersionAxes{}, media.ErrUnavailable
	}
	var out media.VersionAxes
	err := a.transactions.WithAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, _ string) error {
		var err error
		out, err = media.ReadVersionAxesTx(ctx, mediastore.New(tx), wid, id)
		if err != nil {
			return err
		}
		if readRelated != nil {
			if err = readRelated(tx, out); err != nil {
				return err
			}
		}
		return a.transactions.RevalidateAdminTx(ctx, tx, session, mediaperms.ContentReview)
	})
	if err != nil {
		return media.VersionAxes{}, err
	}
	return out, nil
}
