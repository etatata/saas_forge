package media

import (
	"context"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/kernel"
)

// InspectionSource is resolved by the authorized server caller from the exact
// output and the applicable frozen production profile and inspection policy.
type InspectionSource struct {
	WorkVersionID, ResultID, FileID, FileVersionID, FileSHA256 string
	SpecDigest, ProfileDigest, PolicyRef                       string
	DurationMS                                                 int64
}

type InspectionChecks struct {
	Product, Captions, Sync, Composition, Sound, Style string
}

type InspectionEvidence struct {
	ID, WorkspaceID, ActionID, AdminID, Digest string
	Source                                     InspectionSource
	StartMS, EndMS                             int64
	Checks                                     InspectionChecks
	RecordedAt                                 time.Time
}

type InspectionStore interface {
	DBNow(context.Context) (time.Time, error)
	LockWorkVersion(context.Context, string, string) (WorkVersion, error)
	FindWorkOutput(context.Context, string, string) (WorkOutput, bool, error)
	FindInspectionAction(context.Context, string, string, string) (InspectionEvidence, bool, error)
	FindWorkInspection(context.Context, string, string) (InspectionEvidence, bool, error)
	InsertWorkInspection(context.Context, InspectionEvidence) error
}

func (source InspectionSource) valid() bool {
	for _, id := range []string{source.WorkVersionID, source.ResultID, source.FileID, source.FileVersionID} {
		if !workID.MatchString(id) {
			return false
		}
	}
	return workDigest.MatchString(source.FileSHA256) && workDigest.MatchString(source.SpecDigest) &&
		workDigest.MatchString(source.ProfileDigest) && assessmentRef.MatchString(source.PolicyRef) &&
		source.DurationMS > 0 && source.DurationMS <= 600000
}

func (checks InspectionChecks) passCoverage() (valid, allPassed bool) {
	allPassed = true
	for _, result := range []string{checks.Product, checks.Captions, checks.Sync, checks.Composition, checks.Sound, checks.Style} {
		switch result {
		case "passed":
			valid = true
		case "defect":
			valid, allPassed = true, false
		case "unchecked":
			allPassed = false
		default:
			return false, false
		}
	}
	return valid, allPassed
}

func (checks InspectionChecks) supportsDefect(reason string) bool {
	switch reason {
	case "PRODUCT_MISMATCH", "PRICE_MISMATCH", "BRAND_MISMATCH":
		return checks.Product == "defect"
	case "TEXT_MISMATCH":
		return checks.Captions == "defect" || checks.Composition == "defect"
	case "AUDIO_VIDEO_MISMATCH":
		return checks.Sync == "defect" || checks.Sound == "defect"
	case "TRUNCATED_CONTENT":
		return checks.Captions == "defect" || checks.Composition == "defect" || checks.Sound == "defect"
	default:
		return false
	}
}

func (report InspectionEvidence) contentDigest() string {
	content, _ := json.Marshal(struct {
		Source         InspectionSource
		StartMS, EndMS int64
		Checks         InspectionChecks
	}{report.Source, report.StartMS, report.EndMS, report.Checks})
	return compositionDigest(content)
}

func AppendWorkInspectionTx(ctx context.Context, s InspectionStore, wid string, actor AssessmentActor, action string, source InspectionSource, start, end int64, checks InspectionChecks) (InspectionEvidence, error) {
	if s == nil || !workID.MatchString(wid) || !assessmentActorValid(actor, QualityStream) || !workID.MatchString(action) ||
		!source.valid() || start < 0 || end <= start || end > source.DurationMS {
		return InspectionEvidence{}, kernel.ErrInvalid
	}
	if valid, _ := checks.passCoverage(); !valid {
		return InspectionEvidence{}, kernel.ErrInvalid
	}
	version, err := s.LockWorkVersion(ctx, wid, source.WorkVersionID)
	if err != nil {
		return InspectionEvidence{}, err
	}
	output, found, err := s.FindWorkOutput(ctx, wid, source.WorkVersionID)
	if err != nil {
		return InspectionEvidence{}, err
	}
	if !found || version.WorkspaceID != wid || version.ID != source.WorkVersionID || version.SpecDigest != source.SpecDigest ||
		output.WorkspaceID != wid || output.WorkVersionID != version.ID || output.ResultID != source.ResultID ||
		output.File.FileID != source.FileID || output.File.VersionID != source.FileVersionID || output.File.SHA256 != source.FileSHA256 {
		return InspectionEvidence{}, kernel.ErrConflict
	}
	report := InspectionEvidence{WorkspaceID: wid, AdminID: actor.ID, ActionID: action, Source: source, StartMS: start, EndMS: end, Checks: checks}
	report.Digest = report.contentDigest()
	if old, found, err := s.FindInspectionAction(ctx, wid, actor.ID, action); err != nil {
		return InspectionEvidence{}, err
	} else if found {
		if old.Source != source || old.StartMS != start || old.EndMS != end || old.Checks != checks || old.Digest != report.Digest {
			return InspectionEvidence{}, kernel.ErrConflict
		}
		return old, nil
	}
	at, err := s.DBNow(ctx)
	if err != nil {
		return InspectionEvidence{}, err
	}
	if at.IsZero() || at.Before(output.CreatedAt) {
		return InspectionEvidence{}, kernel.ErrConflict
	}
	report.ID = kernel.NewID()
	report.RecordedAt = at.UTC().Truncate(time.Microsecond)
	if err := s.InsertWorkInspection(ctx, report); err != nil {
		return InspectionEvidence{}, err
	}
	return report, nil
}

// RecordInspectedQualityTx appends to the existing quality axis. A prefix is
// retained as a report and cannot stand in for a full-film decision.
func RecordInspectedQualityTx(ctx context.Context, s interface {
	AssessmentStore
	InspectionStore
	LinkWorkInspectionAssessment(context.Context, string, string, string) error
}, wid string, actor AssessmentActor, in AssessmentInput, source InspectionSource, inspectionID, digest string) (AssessmentEvent, error) {
	if s == nil || !workID.MatchString(wid) || !workID.MatchString(inspectionID) || !workDigest.MatchString(digest) ||
		!source.valid() || in.Stream != QualityStream || !assessmentActorValid(actor, QualityStream) {
		return AssessmentEvent{}, kernel.ErrInvalid
	}
	if in.EvidenceID != source.ResultID || in.WorkVersionID != source.WorkVersionID ||
		in.FileID != source.FileID || in.FileVersionID != source.FileVersionID || in.FileSHA256 != source.FileSHA256 {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	report, found, err := s.FindWorkInspection(ctx, wid, inspectionID)
	if err != nil {
		return AssessmentEvent{}, err
	}
	if !found || report.ID != inspectionID || report.WorkspaceID != wid || report.Source != source || report.Digest != digest ||
		report.contentDigest() != digest || report.StartMS != 0 || report.EndMS != source.DurationMS {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	valid, allPassed := report.Checks.passCoverage()
	if !valid || in.State == "passed" && !allPassed || in.State == "defect" && !report.Checks.supportsDefect(in.ReasonCode) {
		return AssessmentEvent{}, kernel.ErrConflict
	}
	proof := AssessmentEvidence{WorkVersionID: source.WorkVersionID, FileID: source.FileID, FileVersionID: source.FileVersionID,
		FileSHA256: source.FileSHA256, SpecDigest: source.SpecDigest, Stream: in.Stream, State: in.State, EvidenceID: source.ResultID,
		EvidenceDigest: report.Digest, PolicyRef: source.PolicyRef, ExpectedRevision: in.ExpectedRevision, OccurredAt: report.RecordedAt}
	event, err := RecordAssessmentTx(ctx, s, wid, actor, in, proof)
	if err != nil {
		return AssessmentEvent{}, err
	}
	if err := s.LinkWorkInspectionAssessment(ctx, wid, event.ID, inspectionID); err != nil {
		return AssessmentEvent{}, err
	}
	return event, nil
}
