package creation

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"
)

type GeneratedPreviewStore interface {
	StageOutputStore
	ReadProject(context.Context, string, string, bool) (ProjectFact, error)
	ReadDocument(context.Context, string, string, bool) (StoryboardDocument, error)
	WriteDocument(context.Context, string, string, string, StoryboardDocument, int64) error
	InsertDocumentVersion(context.Context, string, string, StoryboardDocument) error
	CheckDocumentReferenceFacts(context.Context, string, StoryboardContent) error
	FindGeneratedDocumentOrigin(context.Context, string, string) (string, bool, error)
	InsertGeneratedDocumentOrigin(context.Context, StageOutput, StoryboardDocument) error
}

// AdoptStagePreviewTx creates the initial editable document from published
// exact artifacts. It never overwrites an existing editor head, including a
// later merchant revision of a previously generated preview.
func AdoptStagePreviewTx(ctx context.Context, s GeneratedPreviewStore, script StageOutput, frames []StageOutput, revision int64, at time.Time) (StoryboardDocument, error) {
	return adoptStagePreview(ctx, s, script, frames, nil, revision, at)
}

// AdoptRecoveredStagePreviewTx consumes the exact mixed-run publications
// resolved by the registered workflow recovery executor.
func AdoptRecoveredStagePreviewTx(ctx context.Context, s GeneratedPreviewStore, script StageOutput, frames []StageOutput, recoveryRuns []string, revision int64, at time.Time) (StoryboardDocument, error) {
	if len(recoveryRuns) == 0 || !validOutcomeIDs(recoveryRuns...) || slices.Contains(recoveryRuns, script.RunID) ||
		!slices.ContainsFunc(frames, func(f StageOutput) bool { return f.RunID == recoveryRuns[0] }) {
		return StoryboardDocument{}, kernel.ErrConflict
	}
	return adoptStagePreview(ctx, s, script, frames, recoveryRuns, revision, at)
}

func adoptStagePreview(ctx context.Context, s GeneratedPreviewStore, script StageOutput, frames []StageOutput, recoveryRuns []string, revision int64, at time.Time) (StoryboardDocument, error) {
	if s == nil || script.Kind != "script" || !validStageOutput(script) || len(frames) != len(script.Content.Shots) || revision < 0 || at.IsZero() {
		return StoryboardDocument{}, kernel.ErrInvalid
	}
	project, e := s.ReadProject(ctx, script.WorkspaceID, script.ProjectID, true)
	if e != nil {
		return StoryboardDocument{}, e
	}
	if project.Revision != revision {
		return StoryboardDocument{}, kernel.ErrConflict
	}
	old, e := s.ReadDocument(ctx, script.WorkspaceID, script.ProjectID, true)
	if e == nil {
		return old, nil
	}
	if !errors.Is(e, kernel.ErrNotFound) {
		return StoryboardDocument{}, e
	}
	proof := func(r StageOutput) error {
		stored, found, e := s.FindStageOutput(ctx, r.WorkspaceID, r.JobID)
		if e != nil {
			return e
		}
		if !found || stored.ID != r.ID || !sameStageOutput(stored, r) {
			return kernel.ErrConflict
		}
		_, found, e = s.FindStagePublication(ctx, r.WorkspaceID, r.JobID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		return nil
	}
	if e = proof(script); e != nil {
		return StoryboardDocument{}, e
	}
	raw, _ := json.Marshal(script.Content)
	var content StoryboardContent
	if json.Unmarshal(raw, &content) != nil {
		return StoryboardDocument{}, kernel.ErrConflict
	}
	for n, frame := range frames {
		if !validStageOutput(frame) || frame.Kind != "keyframe" || frame.ItemKey != content.Shots[n].ID || frame.WorkspaceID != script.WorkspaceID || frame.ProjectID != script.ProjectID || frame.TaskID != script.TaskID || frame.RequestID != script.RequestID || (frame.RunID != script.RunID && !slices.Contains(recoveryRuns, frame.RunID)) {
			return StoryboardDocument{}, kernel.ErrConflict
		}
		if e = proof(frame); e != nil {
			return StoryboardDocument{}, e
		}
		id := frame.FileVersionID
		content.Shots[n].KeyframeVersionID = &id
	}
	digest, e := ValidateStoryboardContent(content)
	if e != nil {
		return StoryboardDocument{}, e
	}
	if e = s.CheckDocumentReferenceFacts(ctx, script.WorkspaceID, content); e != nil {
		return StoryboardDocument{}, e
	}
	out := StoryboardDocument{ID: kernel.NewID(), WorkspaceID: script.WorkspaceID, ProjectID: script.ProjectID, Revision: "1", ProjectRevision: strconv.FormatInt(revision, 10), Digest: digest, Content: content, UpdatedAt: at.UTC().Truncate(time.Microsecond)}
	if e = s.WriteDocument(ctx, out.WorkspaceID, out.ProjectID, script.CreatorID, out, 0); e != nil {
		return StoryboardDocument{}, e
	}
	if e = s.InsertDocumentVersion(ctx, out.WorkspaceID, out.ProjectID, out); e != nil {
		return StoryboardDocument{}, e
	}
	if e = s.InsertGeneratedDocumentOrigin(ctx, script, out); e != nil {
		return StoryboardDocument{}, e
	}
	return out, nil
}
