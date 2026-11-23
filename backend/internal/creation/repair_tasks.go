package creation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"

	"dianying.local/backend/internal/kernel"
)

type RepairTaskAuthority struct {
	ID, WorkspaceID, ProjectID, SourceTaskID, SourceRequestID, SourceWorkVersionID, QualityEventID, ScopeDigest, ProjectRevision string
}
type RepairRequestSource struct {
	RequestID, TaskID, ProjectID, ActorID, DraftID, DraftRevision, SkillID, SkillVersionID, Workflow, TaskKind, TaskStatus string
	Ciphertext                                                                                                             []byte
}
type RepairTaskOrigin struct {
	RepairTaskAuthority
	TaskID, RequestID, InputDigest string
	CreatedAt                      time.Time
}
type RepairTaskStore interface {
	AdmissionStore
	DBNow(context.Context) (time.Time, error)
	FindRepairTaskOrigin(context.Context, string, string) (RepairTaskOrigin, bool, error)
	ReadRepairRequestSource(context.Context, string, string) (RepairRequestSource, error)
	InsertRepairTaskOrigin(context.Context, RepairTaskOrigin) error
}

// CloneRepairTaskTx creates a distinct, covered task after the caller verified
// responsibility and current source access. Plaintext never leaves creation.
func (s *Service) CloneRepairTaskTx(ctx context.Context, store RepairTaskStore, a RepairTaskAuthority) (RepairTaskOrigin, error) {
	var empty RepairTaskOrigin
	if !s.ExecutionInputConfigured() || store == nil {
		return empty, ErrUnavailable
	}
	if !validOutcomeIDs(a.ID, a.WorkspaceID, a.ProjectID, a.SourceTaskID, a.SourceRequestID, a.SourceWorkVersionID, a.QualityEventID) || !actionDigestPattern.MatchString(a.ScopeDigest) {
		return empty, kernel.ErrInvalid
	}
	revision, e := strconv.ParseInt(a.ProjectRevision, 10, 64)
	if e != nil || revision < 0 || strconv.FormatInt(revision, 10) != a.ProjectRevision {
		return empty, kernel.ErrInvalid
	}
	if old, found, e := store.FindRepairTaskOrigin(ctx, a.WorkspaceID, a.ID); e != nil {
		return empty, e
	} else if found {
		if old.RepairTaskAuthority != a {
			return empty, kernel.ErrConflict
		}
		return old, nil
	}
	source, e := store.ReadRepairRequestSource(ctx, a.WorkspaceID, a.SourceTaskID)
	if e != nil {
		return empty, e
	}
	if source.RequestID != a.SourceRequestID || source.ProjectID != a.ProjectID || source.TaskID != a.SourceTaskID || source.TaskKind != "single" || source.TaskStatus != "succeeded" || source.Workflow != "marketing_video" {
		return empty, kernel.ErrConflict
	}
	raw, e := s.openInput(a.WorkspaceID, source.ActorID, "request:"+source.RequestID, source.DraftRevision, source.Ciphertext)
	if e != nil {
		return empty, e
	}
	out := RepairTaskOrigin{RepairTaskAuthority: a, TaskID: kernel.NewID(), RequestID: kernel.NewID()}
	sum := sha256.Sum256(raw)
	out.InputDigest = hex.EncodeToString(sum[:])
	encrypted, e := s.sealInput(a.WorkspaceID, source.ActorID, "request:"+out.RequestID, source.DraftRevision, raw)
	if e != nil {
		return empty, e
	}
	at, e := store.DBNow(ctx)
	if e != nil {
		return empty, e
	}
	out.CreatedAt = at
	admitted := Admission{WorkspaceID: a.WorkspaceID, RequestID: out.RequestID, VideoTaskID: out.TaskID, ProjectRef: a.ProjectID, ProjectRevision: a.ProjectRevision, Kind: "single", Status: "awaiting_confirmation", CreatedAt: at}
	inserted, e := store.InsertAdmission(ctx, a.WorkspaceID, AdmissionRecord{Result: admitted, ActorID: source.ActorID, Key: "platform-repair:" + a.ID, Kind: "single", DraftID: source.DraftID, DraftRevision: source.DraftRevision, SkillID: source.SkillID, SkillVersionID: source.SkillVersionID, Workflow: source.Workflow, Ciphertext: encrypted})
	if e != nil {
		return empty, e
	}
	if !inserted {
		return empty, kernel.ErrConflict
	}
	return out, store.InsertRepairTaskOrigin(ctx, out)
}
