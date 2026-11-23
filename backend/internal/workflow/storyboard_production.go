package workflow

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"time"
)

type StoryboardProduction struct {
	ID           string                  `json:"id"`
	WorkspaceID  string                  `json:"workspaceId"`
	ProjectID    string                  `json:"projectId"`
	VideoTaskID  string                  `json:"videoTaskId"`
	RunID        string                  `json:"runId"`
	JobID        string                  `json:"jobId"`
	BudgetID     string                  `json:"budgetId"`
	Revision     string                  `json:"revision"`
	Digest       string                  `json:"digest"`
	Snapshot     json.RawMessage         `json:"-"`
	PreviewBasis *StoryboardPreviewBasis `json:"-"`
	Production   ProductionScope         `json:"-"`
	CreatedAt    time.Time               `json:"createdAt"`
}
type StoryboardPreviewArtifact struct {
	OutputID      string `json:"outputId"`
	ResultID      string `json:"resultId"`
	Digest        string `json:"digest"`
	FileVersionID string `json:"fileVersionId,omitempty"`
}
type StoryboardPreviewBasis struct {
	RootJobID string                      `json:"rootJobId"`
	Cycle     int64                       `json:"cycle"`
	Script    StoryboardPreviewArtifact   `json:"script"`
	Keyframes []StoryboardPreviewArtifact `json:"keyframes"`
}

func (p *StoryboardPreviewBasis) valid() bool {
	if p == nil {
		return true
	}
	validArtifact := func(a StoryboardPreviewArtifact) bool {
		return runUUID.MatchString(a.OutputID) && runUUID.MatchString(a.ResultID) && dagDigest.MatchString(a.Digest)
	}
	if !runUUID.MatchString(p.RootJobID) || p.Cycle < 1 || !validArtifact(p.Script) || p.Script.FileVersionID != "" || len(p.Keyframes) == 0 || len(p.Keyframes) > 200 {
		return false
	}
	for _, frame := range p.Keyframes {
		if !validArtifact(frame) || !runUUID.MatchString(frame.FileVersionID) {
			return false
		}
	}
	return true
}

type StoryboardAction struct{ ActorID, KeyDigest, RequestDigest string }
type StoryboardProductionStore interface {
	FindStoryboardAction(context.Context, string, StoryboardAction) (StoryboardProduction, bool, error)
	InsertStoryboardAction(context.Context, string, StoryboardAction, string) error
	FindBudgetRun(context.Context, string, string, string) (Run, error)
	FindStoryboardProduction(context.Context, string, string, string) (StoryboardProduction, bool, error)
	InsertStoryboardProduction(context.Context, StoryboardProduction) error
	InsertStoryboardJob(context.Context, StoryboardProduction) error
	AppendStoryboardReady(context.Context, StoryboardProduction) error
}

func ReleaseStoryboardTx(ctx context.Context, store StoryboardProductionStore, in StoryboardProduction, baseUnit string, now time.Time, action StoryboardAction) (StoryboardProduction, error) {
	for _, id := range []string{in.WorkspaceID, in.ProjectID, in.VideoTaskID, in.BudgetID, baseUnit} {
		if !runUUID.MatchString(id) {
			return StoryboardProduction{}, kernel.ErrInvalid
		}
	}
	if in.Revision == "" || len(in.Digest) != 64 || !json.Valid(in.Snapshot) || !in.Production.valid(baseUnit) || !in.PreviewBasis.valid() || now.IsZero() {
		return StoryboardProduction{}, kernel.ErrInvalid
	}
	if prior, found, e := store.FindStoryboardAction(ctx, in.WorkspaceID, action); e != nil || found {
		return prior, e
	}
	prior, found, e := store.FindStoryboardProduction(ctx, in.WorkspaceID, in.VideoTaskID, in.Revision)
	if e != nil {
		return prior, e
	}
	if found {
		if prior.Digest != in.Digest || prior.ProjectID != in.ProjectID || prior.BudgetID != in.BudgetID || prior.Production != in.Production {
			return StoryboardProduction{}, kernel.ErrConflict
		}
		if e = store.InsertStoryboardAction(ctx, in.WorkspaceID, action, prior.ID); e != nil {
			return StoryboardProduction{}, e
		}
		return prior, nil
	}
	run, e := store.FindBudgetRun(ctx, in.WorkspaceID, in.VideoTaskID, baseUnit)
	if e != nil {
		return StoryboardProduction{}, e
	}
	if run.ProjectID != in.ProjectID || run.WorkflowType != "marketing_video" {
		return StoryboardProduction{}, kernel.ErrConflict
	}
	in.ID = kernel.NewID()
	in.JobID = kernel.NewID()
	in.RunID = run.ID
	in.CreatedAt = now.UTC().Truncate(time.Microsecond)
	if e = store.InsertStoryboardJob(ctx, in); e != nil {
		return StoryboardProduction{}, e
	}
	if e = store.InsertStoryboardProduction(ctx, in); e != nil {
		return StoryboardProduction{}, e
	}
	if e = store.AppendStoryboardReady(ctx, in); e != nil {
		return StoryboardProduction{}, e
	}
	if e = store.InsertStoryboardAction(ctx, in.WorkspaceID, action, in.ID); e != nil {
		return StoryboardProduction{}, e
	}
	return in, nil
}
