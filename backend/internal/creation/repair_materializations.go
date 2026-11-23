package creation

import (
	"context"
	"encoding/json"
	"reflect"

	"dianying.local/backend/internal/kernel"
)

type RepairFrameMaterializationStore interface {
	LockRepairMaterialization(context.Context, string, string) error
	FindRepairMaterialization(context.Context, string, string) (RepairFrameMaterialization, bool, error)
	InsertRepairMaterialization(context.Context, RepairFrameMaterialization) error
}

type RepairFrameSourceVerifier func(context.Context) (StoryboardDocument, StageOutput, error)

// The caller holds current actor/workspace/project authorization locks before
// entry. Publication takes the origin metadata lock before job/attempt locks;
// the verifier refreshes source and license checks after any origin wait.
func MaterializeRepairFrameTx(ctx context.Context, s RepairFrameMaterializationStore, wid, repairID string, verify RepairFrameSourceVerifier) (RepairFrameMaterialization, error) {
	var out RepairFrameMaterialization
	if s == nil || verify == nil {
		return out, ErrUnavailable
	}
	if !validOutcomeIDs(wid, repairID) {
		return out, kernel.ErrInvalid
	}
	if e := s.LockRepairMaterialization(ctx, wid, repairID); e != nil {
		return out, e
	}
	source, frame, e := verify(ctx)
	if e != nil {
		return out, e
	}
	out, e = BuildRepairFrameMaterialization(repairID, source, frame)
	if e != nil {
		return RepairFrameMaterialization{}, e
	}
	if out.WorkspaceID != wid {
		return RepairFrameMaterialization{}, kernel.ErrConflict
	}
	old, found, e := s.FindRepairMaterialization(ctx, wid, repairID)
	if e != nil {
		return RepairFrameMaterialization{}, e
	}
	if found {
		if !reflect.DeepEqual(old, out) {
			return RepairFrameMaterialization{}, kernel.ErrConflict
		}
		return old, nil
	}
	if e = s.InsertRepairMaterialization(ctx, out); e != nil {
		return RepairFrameMaterialization{}, e
	}
	return out, nil
}

// A repair snapshot is derived content, not a replacement merchant document or
// a new merchant confirmation. Persistence must verify its registered origin.
type RepairFrameMaterialization struct {
	RepairID, WorkspaceID, ProjectID, TaskID, RequestID, RunID string
	SourceDocumentID, SourceRevision, SourceDigest             string
	FrameOutputID, FrameVersionID, FrameSHA256, Digest         string
	Content                                                    StoryboardContent
}

func BuildRepairFrameMaterialization(repairID string, source StoryboardDocument, frame StageOutput) (RepairFrameMaterialization, error) {
	var out RepairFrameMaterialization
	if !validOutcomeIDs(repairID, source.ID, source.WorkspaceID, source.ProjectID) || !source.Confirmed || len(source.Content.Shots) != 1 || !validStageOutput(frame) || frame.Kind != "keyframe" {
		return out, kernel.ErrInvalid
	}
	revision, e := documentInteger(source.Revision)
	if e != nil || revision < 1 {
		return out, kernel.ErrInvalid
	}
	if _, e = documentInteger(source.ProjectRevision); e != nil {
		return out, e
	}
	digest, e := ValidateStoryboardContent(source.Content)
	if e != nil || digest != source.Digest {
		return out, kernel.ErrConflict
	}
	shot := source.Content.Shots[0]
	if frame.WorkspaceID != source.WorkspaceID || frame.ProjectID != source.ProjectID || frame.ItemKey != shot.ID || shot.KeyframeVersionID == nil || !validOutcomeIDs(*shot.KeyframeVersionID) || frame.FileVersionID == *shot.KeyframeVersionID {
		return out, kernel.ErrConflict
	}
	// Copy every nested slice and optional reference before changing the one
	// authorized field. The merchant's frozen source object keeps its identity.
	raw, e := json.Marshal(source.Content)
	if e != nil {
		return out, e
	}
	var content StoryboardContent
	if e = json.Unmarshal(raw, &content); e != nil {
		return out, e
	}
	version := frame.FileVersionID
	content.Shots[0].KeyframeVersionID = &version
	if content.SchemaVersion == 2 && content.NativeVideoPlan != nil {
		// The authorized replacement changes only the frame identity. Derive
		// the same temporal mapping from the original registered native set.
		plan, err := PlanNativeVideo(content, content.NativeVideoPlan.AllowedSeconds, content.NativeVideoPlan.ConstraintDigest)
		if err != nil {
			return out, err
		}
		content.NativeVideoPlan = &plan
	}
	digest, e = ValidateStoryboardContent(content)
	if e != nil {
		return out, e
	}
	return RepairFrameMaterialization{RepairID: repairID, WorkspaceID: frame.WorkspaceID, ProjectID: frame.ProjectID, TaskID: frame.TaskID, RequestID: frame.RequestID, RunID: frame.RunID, SourceDocumentID: source.ID, SourceRevision: source.Revision, SourceDigest: source.Digest, FrameOutputID: frame.ID, FrameVersionID: frame.FileVersionID, FrameSHA256: frame.Digest, Digest: digest, Content: content}, nil
}
