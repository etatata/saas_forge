package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type MarketingStagePreview struct {
	VideoTaskID              string                          `json:"videoTaskId"`
	Status                   string                          `json:"status"`
	ProductionConfirmable    bool                            `json:"productionConfirmable"`
	ProductionRequoteNeeded  bool                            `json:"productionRequoteNeeded,omitempty"`
	KeyframeRequoteAvailable bool                            `json:"keyframeRequoteAvailable,omitempty"`
	Script                   *MarketingPreviewScript         `json:"script,omitempty"`
	Keyframes                []MarketingPreviewFrame         `json:"keyframes"`
	Regenerated              *MarketingRegeneratedStoryboard `json:"regenerated,omitempty"`
	previousRootJobID        string
	previousCycle            int64
	rootJobID                string
	cycle                    int64
}

type MarketingRegeneratedStoryboard struct {
	Content      creation.StoryboardContent `json:"content"`
	TargetShotID string                     `json:"targetShotId,omitempty"`
}

var ErrMarketingPreviewNotReady = fmt.Errorf("%w: marketing preview not ready", kernel.ErrConflict)

type MarketingPreviewArtifact struct {
	OutputID string `json:"outputId"`
	ResultID string `json:"resultId"`
	Digest   string `json:"digest"`
}

type MarketingPreviewScript struct {
	MarketingPreviewArtifact
	Text string `json:"text"`
}

type MarketingPreviewFrame struct {
	MarketingPreviewArtifact
	ShotID        string `json:"shotId"`
	Title         string `json:"title"`
	FileID        string `json:"fileId"`
	FileVersionID string `json:"fileVersionId"`
}

func (s *Service) ReadMarketingStagePreview(ctx context.Context, session identity.Session, wid, project, taskID string) (MarketingStagePreview, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return MarketingStagePreview{}, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, taskID) {
		return MarketingStagePreview{}, identity.ErrInvalid
	}
	var preview MarketingStagePreview
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		source, err := s.loadMarketingPreviewTask(ctx, creates, wid, project, taskID)
		if err != nil {
			return err
		}
		preview, err = readMarketingStagePreviewTx(ctx, tx, creates, source)
		if err != nil {
			return err
		}
		if _, err := s.requestPolicySourceTx(ctx, tx, source, true); err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return MarketingStagePreview{}, err
	}
	return preview, nil
}

func (s *Service) loadMarketingPreviewTask(ctx context.Context, creates *creationstore.Store, wid, project, taskID string) (creation.RequestExecutionIdentity, error) {
	if _, _, err := s.creation.LoadProject(ctx, creates, wid, project, true); err != nil {
		return creation.RequestExecutionIdentity{}, err
	}
	task, found, err := creates.ReadTask(ctx, wid, taskID)
	if err != nil {
		return creation.RequestExecutionIdentity{}, err
	}
	if !found || task.ProjectRef != project || task.WorkflowType != "marketing_video" || task.Kind != "single" {
		return creation.RequestExecutionIdentity{}, identity.ErrNotFound
	}
	return creation.RequestExecutionIdentity{
		WorkspaceID: wid, ProjectID: project, TaskID: taskID, RequestID: task.RequestID, WorkflowType: task.WorkflowType,
	}, nil
}

func readMarketingStagePreviewTx(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, source creation.RequestExecutionIdentity) (MarketingStagePreview, error) {
	wid := source.WorkspaceID
	view := MarketingStagePreview{VideoTaskID: source.TaskID, Status: "pending", Keyframes: []MarketingPreviewFrame{}}
	scope, found, err := creates.FindLatestPreviewScope(ctx, wid, source.TaskID)
	if err != nil {
		return view, err
	}
	if !found {
		task, err := creates.ReadTaskOutcome(ctx, wid, source.TaskID)
		if err == nil && task.Status == "awaiting_input" {
			view.Status = "awaiting_input"
		}
		return view, err
	}
	jobs := workflowstore.New(tx)
	facts, err := jobs.LockExecutionOutcome(ctx, wid, scope.RootJobID)
	if err != nil {
		return view, err
	}
	run := facts.Run
	if run.ID != scope.RunID || run.ProjectID != source.ProjectID || run.RequestID != source.RequestID || run.VideoTaskID != source.TaskID ||
		facts.CommandKind != scope.CommandKind || facts.CommandID != scope.CommandID {
		return view, kernel.ErrConflict
	}
	view.rootJobID, view.cycle = scope.RootJobID, facts.TaskCycle()
	current, err := creates.ReadTaskOutcome(ctx, wid, source.TaskID)
	if err != nil {
		return view, err
	}
	showPrevious := false
	if current.ScopeID == scope.RootJobID && current.Status == "user_not_continued" &&
		facts.CommandKind == workflow.MarketingRegenerationKind && facts.Evaluation.Status != "succeeded" {
		record, found, err := findRegenerationScope(ctx, tx, wid, scope.RootJobID, scope.CommandKind)
		if err != nil {
			return view, err
		}
		if found && record.TaskID == source.TaskID {
			facts, err = regenerationSourceOutcome(ctx, jobs, record)
			if err != nil {
				return view, err
			}
			showPrevious = true
			view.previousRootJobID, view.previousCycle = facts.Run.JobID, facts.TaskCycle()
			view.KeyframeRequoteAvailable, err = releasedKeyframeRegeneration(ctx, tx, creates, current, record)
			if err != nil {
				return view, err
			}
		}
	}
	view.Status = facts.RootStatus
	if facts.RootStatus != "succeeded" && facts.CommandKind != workflow.TaskWaitRecoveryKind {
		return view, nil
	}
	if facts.RootStatus == "succeeded" {
		if facts.Graph == nil || facts.Graph.RootJobID != facts.Run.JobID || facts.Graph.Scope.RunID != facts.Run.ID ||
			facts.Graph.Scope.ProjectID != source.ProjectID || facts.Graph.Scope.TaskID != source.TaskID || facts.Graph.Scope.RequestID != source.RequestID {
			return view, kernel.ErrConflict
		}
		view.Status = facts.Evaluation.Status
		if view.Status == "succeeded" {
			view.Status = "ready"
			if current.ScopeID == scope.RootJobID && (current.Cycle != view.cycle || current.Status == "queued" || current.Status == "running") {
				view.Status = "running"
			}
			view.ProductionConfirmable = !showPrevious && view.Status == "ready" &&
				(current.ScopeID != scope.RootJobID || current.Status == "awaiting_confirmation")
			if view.ProductionConfirmable && current.ScopeID == scope.RootJobID {
				deadline, err := creates.CurrentTaskWaitDeadline(ctx, wid, source.TaskID, creation.WaitForStoryboard)
				if err != nil {
					return view, err
				}
				err = requireTaskWaitUnexpired(ctx, creates, deadline)
				if errors.Is(err, kernel.ErrConflict) {
					view.ProductionConfirmable = false
				} else if err != nil {
					return view, err
				}
			}
			if view.ProductionConfirmable && scope.CommandKind == workflow.MarketingRegenerationKind {
				expiry, err := liveReleasedPreviewExpiry(ctx, tx, current)
				if err != nil {
					return view, err
				}
				view.ProductionRequoteNeeded = expiry != ""
				view.ProductionConfirmable = !view.ProductionRequoteNeeded
			}
		} else if view.Status == "queued" {
			view.Status = "running"
		}
	}
	script, frames, err := marketingPreviewOutputs(ctx, tx, creates, jobs, facts)
	if err != nil {
		return view, err
	}
	view.Script = &MarketingPreviewScript{MarketingPreviewArtifact: marketingPreviewArtifact(script), Text: script.Output.Content.Script}
	byShot := make(map[string]creation.StoryboardShot, len(script.Output.Content.Shots))
	for _, shot := range script.Output.Content.Shots {
		byShot[shot.ID] = shot
	}
	files := filevaultstore.NewVersionIdentityQueries(tx)
	for _, frame := range frames {
		out := frame.Output
		file, err := files.ReadyFileVersion(ctx, wid, out.FileID, out.FileVersionID)
		if err != nil {
			return view, err
		}
		if file.Kind != "image" || file.SHA256 != out.Digest || file.ByteSize != out.ByteSize {
			return view, kernel.ErrConflict
		}
		view.Keyframes = append(view.Keyframes, MarketingPreviewFrame{
			MarketingPreviewArtifact: marketingPreviewArtifact(frame), ShotID: out.ItemKey, Title: byShot[out.ItemKey].Title,
			FileID: file.FileID, FileVersionID: file.VersionID,
		})
	}
	if view.ProductionConfirmable || view.ProductionRequoteNeeded || showPrevious {
		record, found, err := findRegenerationScope(ctx, tx, wid, facts.Run.JobID, facts.CommandKind)
		if err != nil {
			return view, err
		}
		if found || showPrevious {
			content := *script.Output.Content
			content.Shots = slices.Clone(content.Shots)
			if len(content.Shots) != len(view.Keyframes) {
				return view, kernel.ErrConflict
			}
			for i := range content.Shots {
				frame := view.Keyframes[i]
				if frame.ShotID != content.Shots[i].ID {
					return view, kernel.ErrConflict
				}
				content.Shots[i].KeyframeVersionID = &frame.FileVersionID
			}
			target := record.TargetKey
			if showPrevious {
				target = ""
			}
			view.Regenerated = &MarketingRegeneratedStoryboard{Content: content, TargetShotID: target}
		}
	}
	return view, nil
}

func (s *Service) marketingPreviewBasisTx(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, budget billing.MarketingBudget) (*workflow.StoryboardPreviewBasis, error) {
	var frozen marketingQuoteScope
	if len(budget.SourceScope) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(budget.SourceScope, &frozen); err != nil {
		return nil, kernel.ErrConflict
	}
	if frozen.Summary.Digest == "" {
		// Legacy budgets froze prices only and did not select this preview workflow.
		return nil, nil
	}
	if frozen.Kind != "marketing_total" || frozen.Summary.VideoTaskID != budget.VideoTaskID || frozen.Summary.Digest != budget.SourceDigest {
		return nil, kernel.ErrConflict
	}
	source, err := s.loadMarketingPreviewTask(ctx, creates, budget.WorkspaceID, budget.ProjectID, budget.VideoTaskID)
	if err != nil {
		return nil, err
	}
	view, err := readMarketingStagePreviewTx(ctx, tx, creates, source)
	if err != nil {
		return nil, err
	}
	if !view.ProductionConfirmable || view.Script == nil || len(view.Keyframes) == 0 {
		return nil, ErrMarketingPreviewNotReady
	}
	basis := &workflow.StoryboardPreviewBasis{
		RootJobID: view.rootJobID, Cycle: view.cycle,
		Script:    workflow.StoryboardPreviewArtifact{OutputID: view.Script.OutputID, ResultID: view.Script.ResultID, Digest: view.Script.Digest},
		Keyframes: make([]workflow.StoryboardPreviewArtifact, 0, len(view.Keyframes)),
	}
	for _, frame := range view.Keyframes {
		basis.Keyframes = append(basis.Keyframes, workflow.StoryboardPreviewArtifact{
			OutputID: frame.OutputID, ResultID: frame.ResultID, Digest: frame.Digest, FileVersionID: frame.FileVersionID,
		})
	}
	return basis, nil
}

func marketingPreviewArtifact(in creationstore.PublishedStageOutput) MarketingPreviewArtifact {
	return MarketingPreviewArtifact{OutputID: in.Output.ID, ResultID: in.ResultID, Digest: in.Output.Digest}
}

func marketingPreviewOutputs(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, jobs *workflowstore.Store, facts workflow.ExecutionOutcome) (creationstore.PublishedStageOutput, []creationstore.PublishedStageOutput, error) {
	var script creationstore.PublishedStageOutput
	var lineage []workflow.TaskWaitRecoveryLink
	run := facts.Run
	scope := workflow.DAGScope{WorkspaceID: run.WorkspaceID, ProjectID: run.ProjectID, RunID: run.ID, TaskID: run.VideoTaskID, RequestID: run.RequestID}
	var err error
	var retained []creationstore.PublishedStageOutput
	var target string
	switch facts.CommandKind {
	case "stage_start", workflow.MarketingRegenerationKind:
		result, found, err := jobs.FindJobResult(ctx, scope.WorkspaceID, run.JobID)
		if err != nil {
			return script, nil, err
		}
		if !found || result.Status != "succeeded" || result.RunID != scope.RunID || result.ID != facts.Graph.RootResultID {
			return script, nil, kernel.ErrConflict
		}
		record, found, err := findRegenerationScope(ctx, tx, scope.WorkspaceID, run.JobID, facts.CommandKind)
		if err != nil {
			return script, nil, err
		}
		if found && record.Kind == billing.RegenerateKeyframe {
			target = record.TargetKey
			script, retained, err = regenerationSourcePreview(ctx, tx, record)
		} else {
			script, err = previewStagePublication(ctx, creates, scope, run.JobID, result.ID, "script")
		}
		if err != nil {
			return script, nil, err
		}
	case workflow.TaskWaitRecoveryKind:
		command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, scope.WorkspaceID, scope.RunID, run.JobID)
		if err != nil {
			return script, nil, err
		}
		terms, err := command.Terms()
		if err != nil || terms.IsProduction() || command.ProjectID != scope.ProjectID || command.TaskID != scope.TaskID || command.ExpiryEventID != facts.CommandID {
			return script, nil, kernel.ErrConflict
		}
		lineage, err = jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
		if err != nil {
			return script, nil, err
		}
		if len(lineage) == 0 {
			return script, nil, kernel.ErrConflict
		}
		original := lineage[len(lineage)-1].Terms.Source
		out, err := waitRecoveryPreviewScript(ctx, creates, scope, original)
		if err != nil {
			return script, nil, err
		}
		script = creationstore.PublishedStageOutput{Output: out, ResultID: original.RootResultID}
	default:
		return script, nil, kernel.ErrConflict
	}
	if script.Output.Content == nil {
		return script, nil, kernel.ErrConflict
	}
	if digest, err := creation.ValidateStoryboardContent(*script.Output.Content); err != nil || digest != script.Output.Digest {
		return script, nil, kernel.ErrConflict
	}
	nodes := make(map[string]workflow.DAGNodeFact, len(facts.Nodes))
	for _, node := range facts.Nodes {
		nodes[node.Key] = node
	}
	frames := make([]creationstore.PublishedStageOutput, 0, len(script.Output.Content.Shots))
	for i, shot := range script.Output.Content.Shots {
		if target != "" && shot.ID != target {
			for _, previous := range retained {
				if previous.Output.ItemKey == shot.ID {
					frames = append(frames, previous)
					break
				}
			}
			continue
		}
		key := m1NodeKey("frame", i)
		node, present := nodes[key]
		if present && node.JobState != "succeeded" {
			continue
		}
		var frame creationstore.PublishedStageOutput
		if len(lineage) > 0 {
			if !present && slices.ContainsFunc(lineage[0].Terms.Demand.Nodes, func(node workflow.TaskWaitDemandNode) bool { return node.NodeKey == key }) {
				if facts.RootStatus == "succeeded" {
					return script, nil, kernel.ErrConflict
				}
				continue
			}
			frame, err = waitRecoveryStageOutput(ctx, creates, scope, lineage, facts.Nodes, key, shot.ID, "keyframe")
		} else {
			if !present || node.Checkpoint == nil || node.ResultID != node.Checkpoint.ResultID {
				return script, nil, kernel.ErrConflict
			}
			frame, err = previewStagePublication(ctx, creates, scope, node.JobID, node.ResultID, "keyframe")
			if err == nil && (frame.Output.ItemKey != shot.ID || frame.Output.Digest != node.Checkpoint.OutputDigest) {
				return script, nil, kernel.ErrConflict
			}
		}
		if err != nil {
			return script, nil, err
		}
		frames = append(frames, frame)
	}
	return script, frames, nil
}

func previewStagePublication(ctx context.Context, creates *creationstore.Store, scope workflow.DAGScope, job, result, kind string) (creationstore.PublishedStageOutput, error) {
	out, found, err := creates.FindPublishedStageOutput(ctx, scope.WorkspaceID, result)
	if err != nil {
		return creationstore.PublishedStageOutput{}, err
	}
	if !found || out.ProjectID != scope.ProjectID || out.TaskID != scope.TaskID || out.RequestID != scope.RequestID || out.RunID != scope.RunID || out.JobID != job || out.Kind != kind {
		return creationstore.PublishedStageOutput{}, kernel.ErrConflict
	}
	return creationstore.PublishedStageOutput{Output: out, ResultID: result}, nil
}
