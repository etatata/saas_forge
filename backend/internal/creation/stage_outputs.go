package creation

import (
	"bytes"
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"time"
)

// StageOutput records the actual generated business artifact. It is not a
// prompt/response diagnostic envelope and is invisible as completed until its
// original fenced job result publishes it.
type StageOutput struct {
	ID, WorkspaceID, ProjectID, TaskID, RequestID, RunID, JobID, AttemptID, CreatorID string
	Kind, ItemKey, InputDigest, Digest                                                string
	Content                                                                           *StoryboardContent
	FileID, FileVersionID, ContentType                                                string
	ByteSize, DurationMS                                                              int64
	Width, Height                                                                     int
	CreatedAt                                                                         time.Time
}
type StageOutputStore interface {
	FindStageOutput(context.Context, string, string) (StageOutput, bool, error)
	InsertStageOutput(context.Context, StageOutput) error
	FindStagePublication(context.Context, string, string) (string, bool, error)
	InsertStagePublication(context.Context, StageOutput, string) error
}

func validStageOutput(r StageOutput) bool {
	if !validOutcomeIDs(r.ID, r.WorkspaceID, r.ProjectID, r.TaskID, r.RequestID, r.RunID, r.JobID, r.AttemptID, r.CreatorID) || !actionDigestPattern.MatchString(r.InputDigest) || !actionDigestPattern.MatchString(r.Digest) || r.CreatedAt.IsZero() || !draftID.MatchString(r.ItemKey) {
		return false
	}
	switch r.Kind {
	case "script":
		if r.Content == nil || r.FileID != "" || r.FileVersionID != "" || r.ContentType != "" || r.ByteSize != 0 || r.Width != 0 || r.Height != 0 || r.DurationMS != 0 {
			return false
		}
		digest, e := ValidateStoryboardContent(*r.Content)
		return e == nil && digest == r.Digest
	case "keyframe":
		return r.Content == nil && validOutcomeIDs(r.FileID, r.FileVersionID) && r.ContentType == "image/png" && r.ByteSize > 0 && r.Width > 0 && r.Height > 0 && r.DurationMS == 0
	case "video":
		return r.Content == nil && validOutcomeIDs(r.FileID, r.FileVersionID) && r.ContentType == "video/mp4" && r.ByteSize > 0 && r.Width > 0 && r.Height > 0 && r.DurationMS > 0
	default:
		return false
	}
}
func sameStageOutput(a, b StageOutput) bool {
	a.ID = b.ID
	a.CreatedAt = b.CreatedAt
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
func StageOutputTx(ctx context.Context, s StageOutputStore, r StageOutput) (StageOutput, error) {
	if s == nil || !validStageOutput(r) {
		return StageOutput{}, kernel.ErrInvalid
	}
	r.CreatedAt = r.CreatedAt.UTC().Truncate(time.Microsecond)
	old, found, e := s.FindStageOutput(ctx, r.WorkspaceID, r.JobID)
	if e != nil {
		return StageOutput{}, e
	}
	if found {
		if !sameStageOutput(old, r) {
			return StageOutput{}, kernel.ErrConflict
		}
		return old, nil
	}
	if e = s.InsertStageOutput(ctx, r); e != nil {
		return StageOutput{}, e
	}
	return r, nil
}
func PublishStageOutputTx(ctx context.Context, s StageOutputStore, r StageOutput, result string) error {
	if s == nil || !validStageOutput(r) || !validOutcomeIDs(result) {
		return kernel.ErrInvalid
	}
	old, found, e := s.FindStageOutput(ctx, r.WorkspaceID, r.JobID)
	if e != nil {
		return e
	}
	if !found || old.ID != r.ID || !sameStageOutput(old, r) {
		return kernel.ErrConflict
	}
	previous, published, e := s.FindStagePublication(ctx, r.WorkspaceID, r.JobID)
	if e != nil {
		return e
	}
	if published {
		if previous != result {
			return kernel.ErrConflict
		}
		return nil
	}
	return s.InsertStagePublication(ctx, r, result)
}
