package media

import (
	"context"
	"math"
	"time"

	"dianying.local/backend/internal/kernel"
)

const (
	TechnicalStream     = "technical"
	MachineReviewStream = "machine_review"
	ManualReviewStream  = "manual_review"
	QualityStream       = "quality"
	AcceptanceStream    = "acceptance"
)

type AssessmentInput struct {
	ActionID, WorkVersionID, FileID, FileVersionID, FileSHA256 string
	Stream, State, ReasonCode, EvidenceID                      string
	ExpectedRevision                                           int64
}
type AssessmentActor struct{ Domain, ID, ProducerRef string }
type AssessmentEvidence struct {
	WorkVersionID, FileID, FileVersionID, FileSHA256, SpecDigest            string
	Stream, State, EvidenceID, EvidenceDigest, PolicyRef, TechnicalResultID string
	ExpectedRevision                                                        int64
	OccurredAt                                                              time.Time
}
type AssessmentEvent struct {
	ID, WorkspaceID string
	Input           AssessmentInput
	Actor           AssessmentActor
	Evidence        AssessmentEvidence
	Revision        int64
	ReasonClass     string
	RecordedAt      time.Time
}
type AssessmentHead struct {
	State, EventID, ReasonCode, ReasonClass, PolicyRef string
	Revision                                           int64
}
type ReviewAxis struct{ Machine, Manual AssessmentHead }
type VersionAxes struct {
	Version             WorkVersion
	Output              *WorkOutput
	Technical           AssessmentHead
	Review              ReviewAxis
	Quality, Acceptance AssessmentHead
}
type AssessmentQueries interface {
	VersionQueries
	LockAssessmentVersion(context.Context, string, string) (WorkVersion, error)
	FindAssessmentHead(context.Context, string, string, string) (AssessmentHead, bool, error)
}
type AssessmentStore interface {
	AssessmentQueries
	LockWorkVersion(context.Context, string, string) (WorkVersion, error)
	DBNow(context.Context) (time.Time, error)
	FindAssessmentAction(context.Context, string, AssessmentActor, string) (AssessmentEvent, bool, error)
	FindTechnicalAssessment(context.Context, string, string) (AssessmentEvent, bool, error)
	InsertAssessmentEvent(context.Context, AssessmentEvent) error
	AdvanceAssessmentHead(context.Context, AssessmentEvent, int64) error
	AppendAssessmentOutbox(context.Context, AssessmentEvent) error
}
type AxesEligibility struct{ Technical, Review, Quality, Accepted bool }

func defaultAssessmentHead(stream string) AssessmentHead {
	state := "unreviewed"
	switch stream {
	case TechnicalStream:
		state = "pending"
	case MachineReviewStream:
		state = "unknown"
	case AcceptanceStream:
		state = "unaccepted"
	}
	return AssessmentHead{State: state}
}
func ReadVersionAxesTx(ctx context.Context, s AssessmentQueries, wid, id string) (VersionAxes, error) {
	if s == nil || !workID.MatchString(wid) || !workID.MatchString(id) {
		return VersionAxes{}, kernel.ErrInvalid
	}
	v, err := s.LockAssessmentVersion(ctx, wid, id)
	if err != nil {
		return VersionAxes{}, err
	}
	if v.WorkspaceID != wid || v.ID != id {
		return VersionAxes{}, kernel.ErrConflict
	}
	out := VersionAxes{Version: v}
	if output, found, err := s.FindWorkOutput(ctx, wid, id); err != nil {
		return VersionAxes{}, err
	} else if found {
		if output.WorkspaceID != wid || output.WorkVersionID != id {
			return VersionAxes{}, kernel.ErrConflict
		}
		out.Output = &output
	}
	for _, entry := range []struct {
		stream string
		head   *AssessmentHead
	}{{TechnicalStream, &out.Technical}, {MachineReviewStream, &out.Review.Machine}, {ManualReviewStream, &out.Review.Manual}, {QualityStream, &out.Quality}, {AcceptanceStream, &out.Acceptance}} {
		h, found, err := s.FindAssessmentHead(ctx, wid, id, entry.stream)
		if err != nil {
			return VersionAxes{}, err
		}
		if !found {
			h = defaultAssessmentHead(entry.stream)
		} else if out.Output == nil || h.Revision < 1 || !workID.MatchString(h.EventID) || !assessmentState(entry.stream, h.State) {
			return VersionAxes{}, kernel.ErrConflict
		}
		*entry.head = h
	}
	return out, nil
}
func EvaluateVersionAxes(a VersionAxes) AxesEligibility {
	if a.Output == nil {
		return AxesEligibility{}
	}
	return AxesEligibility{Technical: a.Technical.State == "succeeded", Review: a.Review.Machine.State == "passed" && a.Review.Manual.State != "rejected", Quality: a.Quality.State == "passed", Accepted: a.Acceptance.State == "accepted"}
}

func assessmentState(stream, state string) bool {
	switch stream {
	case TechnicalStream:
		return state == "succeeded" || state == "failed"
	case MachineReviewStream:
		return state == "pending" || state == "passed" || state == "rejected" || state == "unavailable"
	case ManualReviewStream:
		return state == "passed" || state == "rejected"
	case QualityStream:
		return state == "passed" || state == "defect"
	case AcceptanceStream:
		return state == "accepted" || state == "needs_repair" || state == "declined"
	}
	return false
}
func assessmentActorValid(actor AssessmentActor, stream string) bool {
	switch stream {
	case TechnicalStream, MachineReviewStream:
		return actor.Domain == "system" && actor.ID == "" && assessmentRef.MatchString(actor.ProducerRef)
	case ManualReviewStream, QualityStream:
		return actor.Domain == "admin" && workID.MatchString(actor.ID) && actor.ProducerRef == ""
	case AcceptanceStream:
		return actor.Domain == "merchant" && workID.MatchString(actor.ID) && actor.ProducerRef == ""
	}
	return false
}
func RecordAssessmentTx(ctx context.Context, s AssessmentStore, wid string, actor AssessmentActor, in AssessmentInput, proof AssessmentEvidence) (AssessmentEvent, error) {
	if s == nil || !assessmentActorValid(actor, in.Stream) || !assessmentState(in.Stream, in.State) || in.ExpectedRevision < 0 || in.ExpectedRevision == math.MaxInt64 {
		return AssessmentEvent{}, kernel.ErrInvalid
	}
	for _, id := range []string{wid, in.ActionID, in.WorkVersionID, in.FileID, in.FileVersionID, in.EvidenceID} {
		if !workID.MatchString(id) {
			return AssessmentEvent{}, kernel.ErrInvalid
		}
	}
	class, valid := assessmentReason(in.Stream, in.State, in.ReasonCode)
	if !valid || !workDigest.MatchString(in.FileSHA256) || !workDigest.MatchString(proof.EvidenceDigest) || !assessmentRef.MatchString(proof.PolicyRef) {
		return AssessmentEvent{}, kernel.ErrInvalid
	}
	if in.Stream == TechnicalStream {
		if !workID.MatchString(proof.TechnicalResultID) {
			return AssessmentEvent{}, kernel.ErrInvalid
		}
	} else if proof.TechnicalResultID != "" {
		return AssessmentEvent{}, kernel.ErrInvalid
	}
	v, err := s.LockWorkVersion(ctx, wid, in.WorkVersionID)
	if err != nil {
		return AssessmentEvent{}, err
	}
	o, found, err := s.FindWorkOutput(ctx, wid, in.WorkVersionID)
	if err != nil {
		return AssessmentEvent{}, err
	}
	if !found || v.WorkspaceID != wid || v.ID != in.WorkVersionID || o.File.FileID != in.FileID || o.File.VersionID != in.FileVersionID || o.File.SHA256 != in.FileSHA256 {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	if proof.WorkVersionID != in.WorkVersionID || proof.FileID != in.FileID || proof.FileVersionID != in.FileVersionID || proof.FileSHA256 != in.FileSHA256 || proof.SpecDigest != v.SpecDigest || proof.Stream != in.Stream || proof.State != in.State || proof.EvidenceID != in.EvidenceID || proof.ExpectedRevision != in.ExpectedRevision {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	if old, found, err := s.FindAssessmentAction(ctx, wid, actor, in.ActionID); err != nil {
		return AssessmentEvent{}, err
	} else if found {
		a, b := old.Evidence, proof
		a.OccurredAt = time.Time{}
		b.OccurredAt = time.Time{}
		if old.Input != in || old.Actor != actor || a != b {
			return AssessmentEvent{}, kernel.ErrConflict
		}
		return old, nil
	}
	if in.Stream == TechnicalStream {
		if _, found, err := s.FindTechnicalAssessment(ctx, wid, proof.TechnicalResultID); err != nil {
			return AssessmentEvent{}, err
		} else if found {
			return AssessmentEvent{}, kernel.ErrConflict
		}
	}
	head, found, err := s.FindAssessmentHead(ctx, wid, in.WorkVersionID, in.Stream)
	if err != nil {
		return AssessmentEvent{}, err
	}
	if !found {
		head = defaultAssessmentHead(in.Stream)
	}
	if head.Revision != in.ExpectedRevision {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	at, err := s.DBNow(ctx)
	if err != nil {
		return AssessmentEvent{}, err
	}
	at = at.UTC().Truncate(time.Microsecond)
	proof.OccurredAt = proof.OccurredAt.UTC().Truncate(time.Microsecond)
	if at.IsZero() || proof.OccurredAt.IsZero() || proof.OccurredAt.Before(v.CreatedAt) || proof.OccurredAt.After(at) {
		return AssessmentEvent{}, kernel.ErrInvalid
	}
	e := AssessmentEvent{ID: kernel.NewID(), WorkspaceID: wid, Input: in, Actor: actor, Evidence: proof, Revision: head.Revision + 1, ReasonClass: class, RecordedAt: at}
	if err := s.InsertAssessmentEvent(ctx, e); err != nil {
		return AssessmentEvent{}, err
	}
	if err := s.AdvanceAssessmentHead(ctx, e, head.Revision); err != nil {
		return AssessmentEvent{}, err
	}
	if err := s.AppendAssessmentOutbox(ctx, e); err != nil {
		return AssessmentEvent{}, err
	}
	return e, nil
}

// RequireAcceptedVersionAxesTx checks only these four facts. Callers must also
// check current purpose, license, workspace, storage and billing authorization.
func RequireAcceptedVersionAxesTx(ctx context.Context, s AssessmentQueries, wid, id string) (VersionAxes, error) {
	a, err := ReadVersionAxesTx(ctx, s, wid, id)
	if err != nil {
		return VersionAxes{}, err
	}
	gate := EvaluateVersionAxes(a)
	if !gate.Technical || !gate.Review || !gate.Quality || !gate.Accepted {
		return VersionAxes{}, kernel.ErrForbidden
	}
	return a, nil
}
