package creation

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"

	"dianying.local/backend/internal/identity"
)

type AdmissionInput struct {
	ProjectRef, DraftID, Revision, Key string
	LicenseRegion                      string
	Batch                              bool
}
type Admission struct {
	LicenseRegion   *string   `json:"licenseRegion,omitempty"`
	WorkspaceID     string    `json:"workspaceId"`
	RequestID       string    `json:"requestId"`
	VideoTaskID     string    `json:"videoTaskId"`
	ProjectRef      string    `json:"projectRef"`
	ProjectRevision string    `json:"projectRevision"`
	Kind            string    `json:"kind"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

func ValidLicenseRegion(region string) bool {
	return len(region) == 2 && region[0] >= 'A' && region[0] <= 'Z' && region[1] >= 'A' && region[1] <= 'Z'
}

func validActionKey(key string) bool {
	return len(key) > 0 && len(key) <= 128 && strings.TrimSpace(key) == key && !strings.ContainsFunc(key, unicode.IsControl)
}
func validAdmission(in AdmissionInput) bool {
	revision, err := strconv.ParseInt(in.Revision, 10, 64)
	return (in.LicenseRegion == "" || ValidLicenseRegion(in.LicenseRegion)) && projectID.MatchString(in.ProjectRef) && draftID.MatchString(in.DraftID) && validActionKey(in.Key) && err == nil && revision > 0 && strconv.FormatInt(revision, 10) == in.Revision
}
func (s *Service) replayAdmission(ctx context.Context, store AdmissionStore, session identity.Session, wid string, in AdmissionInput) (Admission, bool, error) {
	record, found, err := store.FindAdmission(ctx, wid, session.UserID, in.Key)
	if err != nil || !found {
		return Admission{}, found, err
	}
	kind := "single"
	if in.Batch {
		kind = "batch"
	}
	if record.Result.ProjectRef != in.ProjectRef || record.DraftID != in.DraftID || record.Revision != in.Revision || record.Kind != kind {
		return Admission{}, false, identity.ErrConflict
	}
	source, err := s.RequestInputTx(ctx, store, session, wid, record.Result.RequestID)
	if err != nil {
		return Admission{}, false, err
	}
	if (source.LicenseRegion == nil && in.LicenseRegion != "") || (source.LicenseRegion != nil && *source.LicenseRegion != in.LicenseRegion) {
		return Admission{}, false, identity.ErrConflict
	}
	record.Result.LicenseRegion = source.LicenseRegion
	return record.Result, true, nil
}

// AdmitInputTx owns the sending decision. Its store participates in the live
// merchant transaction; saving and read-only summaries never call this method.
// The second result distinguishes a new admission from an idempotent replay.
func (s *Service) AdmitInputTx(ctx context.Context, store AdmissionStore, session identity.Session, wid string, in AdmissionInput) (Admission, bool, error) {
	if s == nil || store == nil || session.IdentityDomain != identity.Merchant || !validAdmission(in) {
		return Admission{}, false, identity.ErrInvalid
	}
	if out, found, err := s.replayAdmission(ctx, store, session, wid, in); err != nil || found {
		return out, false, err
	}
	if !ValidLicenseRegion(in.LicenseRegion) {
		return Admission{}, false, identity.ErrInvalid
	}
	revision, err := store.LockProject(ctx, wid, in.ProjectRef)
	if err != nil {
		return Admission{}, false, err
	}
	if out, found, err := s.replayAdmission(ctx, store, session, wid, in); err != nil || found {
		return out, false, err
	}
	if err := store.RequireUnrestricted(ctx, wid); err != nil {
		return Admission{}, false, err
	}
	source, err := s.ResolveInputSource(ctx, store, session, wid, in.DraftID, in.Revision, true)
	if err != nil {
		return Admission{}, false, err
	}
	if !source.Summary.InputReady {
		return Admission{}, false, identity.ErrInvalid
	}
	skill := source.Summary.Skill
	if skill.VersionID == nil || !projectID.MatchString(*skill.VersionID) || !projectID.MatchString(skill.SkillID) || skill.Workflow == "" {
		return Admission{}, false, ErrUnavailable
	}
	now := s.now().UTC()
	out := Admission{LicenseRegion: &in.LicenseRegion, WorkspaceID: wid, RequestID: identity.NewID(), VideoTaskID: identity.NewID(), ProjectRef: in.ProjectRef, ProjectRevision: strconv.FormatInt(revision, 10), Kind: "single", Status: "awaiting_confirmation", CreatedAt: now}
	kind := "single"
	if in.Batch {
		kind = "batch"
		out.Kind = "batch_parent"
	}
	frozenInput := *source.Draft.Content
	frozenInput.LicenseRegion = &in.LicenseRegion
	frozenInput.SamplePolicy = selectedSamplePolicy(frozenInput, skill)
	if profile := source.Summary.ProductionProfile; profile != nil {
		frozenInput.ProductionProfile = profile
		version, key := profile.SkillVersionID, profile.Profile.Key
		frozenInput.SkillVersionID = &version
		frozenInput.ProductionProfileKey = &key
	}
	if err := ValidateFrozenProductionProfile(frozenInput, *skill.VersionID); err != nil {
		return Admission{}, false, err
	}
	raw, err := json.Marshal(frozenInput)
	if err != nil {
		return Admission{}, false, err
	}
	encrypted, err := s.sealInput(wid, session.UserID, "request:"+out.RequestID, in.Revision, raw)
	if err != nil {
		return Admission{}, false, err
	}
	inserted, err := store.InsertAdmission(ctx, wid, AdmissionRecord{Result: out, ActorID: session.UserID, Key: in.Key, Kind: kind, DraftID: in.DraftID, DraftRevision: in.Revision, SkillID: skill.SkillID, SkillVersionID: *skill.VersionID, Workflow: skill.Workflow, Ciphertext: encrypted})
	if err != nil {
		return Admission{}, false, err
	}
	if !inserted {
		existing, found, err := s.replayAdmission(ctx, store, session, wid, in)
		if err != nil {
			return Admission{}, false, err
		}
		if !found {
			return Admission{}, false, identity.ErrConflict
		}
		return existing, false, nil
	}
	return out, true, nil
}

// RequestInputTx reads only the initiating merchant's frozen private source.
// Execution access needs a separately validated job association.
func (s *Service) RequestInputTx(ctx context.Context, store AdmissionStore, session identity.Session, wid, requestID string) (InputContent, error) {
	var out InputContent
	if !s.inputsEnabled() {
		return out, ErrUnavailable
	}
	if store == nil || session.IdentityDomain != identity.Merchant || !projectID.MatchString(requestID) {
		return out, identity.ErrNotFound
	}
	frozen, found, err := store.ReadRequestInput(ctx, wid, requestID, session.UserID)
	if err != nil {
		return out, err
	}
	if !found {
		return out, identity.ErrNotFound
	}
	raw, err := s.openInput(wid, session.UserID, "request:"+requestID, frozen.Revision, frozen.Ciphertext)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil {
		return InputContent{}, ErrUnavailable
	}
	return out, nil
}
