package application

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func (g *m1Generator) currentWaitRecoveryFunding(ctx context.Context, creates *creationstore.Store, jobs *workflowstore.Store, payments *billingstore.Store, budget billing.MarketingBudget, command workflow.ExecutionCommand, revision int64) (m1WaitRecoveryFunding, error) {
	r := *command.WaitRecovery
	if r.WorkspaceID != g.cfg.WorkspaceID || r.TaskID != g.cfg.TaskID {
		return m1WaitRecoveryFunding{}, kernel.ErrConflict
	}
	root, err := jobs.ReadExecutionRoot(ctx, r.WorkspaceID, r.RootJobID)
	if err != nil {
		return m1WaitRecoveryFunding{}, err
	}
	if root.CommandKind != workflow.TaskWaitRecoveryKind || root.Run.ProjectRevision != revision || root.Run.UnitID != r.UnitID || root.Run.ID != r.RunID {
		return m1WaitRecoveryFunding{}, kernel.ErrConflict
	}
	current, err := creates.ReadTaskOutcome(ctx, r.WorkspaceID, r.TaskID)
	if err != nil {
		return m1WaitRecoveryFunding{}, err
	}
	if current.ProjectID != r.ProjectID || current.ScopeID != r.RootJobID || (current.Status != "queued" && current.Status != "running") {
		return m1WaitRecoveryFunding{}, errM1GenerationSuspended
	}
	closed, err := creates.CurrentTaskControlClosed(ctx, r.WorkspaceID, r.TaskID)
	if err != nil {
		return m1WaitRecoveryFunding{}, err
	}
	if closed {
		return m1WaitRecoveryFunding{}, errM1GenerationSuspended
	}
	funding, err := readM1WaitRecoveryFunding(ctx, payments, budget, r)
	if err != nil {
		return funding, err
	}
	funding.lineage, err = jobs.ReadTaskWaitRecoveryLineage(ctx, r, funding.Terms)
	return funding, err
}

func (g *m1Generator) authorizeScopedPublication(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) error {
	jobs := workflowstore.New(tx)
	if _, found, err := jobs.FindJobResult(ctx, in.Job.WorkspaceID, in.Job.JobID); err != nil {
		return err
	} else if found {
		return workflow.RequireExecutionIdentityTx(ctx, jobs, in.Job)
	}
	_, err := g.gates(ctx, tx, in)
	return err
}

func (g *m1Generator) waitRecoveryRoot(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	err := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		scope, err := g.gates(ctx, tx, in)
		if err != nil {
			return err
		}
		if scope.recovery == nil || scope.input.Command.Node != nil || in.Job.Kind != workflow.TaskWaitRecoveryKind {
			return kernel.ErrConflict
		}
		if scope.recovery.Terms.IsProduction() && (g.compose.Execute == nil || scope.input.Command.Production.IsSample() && len(scope.samplePrefix.clips) == 0) {
			return creation.ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return WorkflowStageResult{}, err
	}
	return WorkflowStageResult{Status: "succeeded", AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error {
		return g.authorizeScopedPublication(ctx, tx, in)
	}, Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		_, err := workflow.InstallTaskWaitRecoveryDAGTx(ctx, workflowstore.New(tx), result)
		return err
	}}, nil
}

// Reused outputs keep their old run, physical result and checkpoint. Newly
// funded outputs must be the successful result of the approved new node.
func waitRecoveryStageOutput(ctx context.Context, creates *creationstore.Store, scope workflow.DAGScope, lineage []workflow.TaskWaitRecoveryLink, current []workflow.DAGNodeFact, key, item, kind string) (creationstore.PublishedStageOutput, error) {
	var selected workflow.TaskWaitRecoveryNode
	var run string
	for _, link := range lineage {
		for _, frozen := range link.Terms.Source.Nodes {
			if frozen.Key == key {
				selected, run = frozen, link.Terms.Source.RunID
				break
			}
		}
		if run != "" {
			break
		}
	}
	for _, pending := range lineage[0].Terms.Demand.Nodes {
		if pending.NodeKey != key {
			continue
		}
		if pending.ItemKey != item || selected.State == "succeeded" {
			return creationstore.PublishedStageOutput{}, kernel.ErrConflict
		}
		selected = workflow.TaskWaitRecoveryNode{}
		run = scope.RunID
		for _, node := range current {
			if node.Key == key {
				selected = workflow.TaskWaitRecoveryNode{Key: key, JobID: node.JobID, ResultID: node.ResultID, State: node.JobState, Checkpoint: node.Checkpoint}
				break
			}
		}
		break
	}
	if selected.State != "succeeded" || selected.Checkpoint == nil || selected.ResultID == "" || selected.Checkpoint.ResultID != selected.ResultID {
		return creationstore.PublishedStageOutput{}, kernel.ErrConflict
	}
	out, found, err := creates.FindPublishedStageOutput(ctx, scope.WorkspaceID, selected.ResultID)
	if err != nil {
		return creationstore.PublishedStageOutput{}, err
	}
	if !found || out.ProjectID != scope.ProjectID || out.TaskID != scope.TaskID || out.RequestID != scope.RequestID ||
		out.JobID != selected.JobID || out.RunID != run || out.Digest != selected.Checkpoint.OutputDigest || out.ItemKey != item || out.Kind != kind {
		return creationstore.PublishedStageOutput{}, kernel.ErrConflict
	}
	return creationstore.PublishedStageOutput{Output: out, ResultID: selected.ResultID}, nil
}

func readActiveWaitRecoveryPreview(ctx context.Context, creates *creationstore.Store, jobs *workflowstore.Store, wid, task string) (workflow.TaskWaitRecoveryCommand, error) {
	current, err := creates.ReadTaskOutcome(ctx, wid, task)
	if err != nil || current.ScopeID == "" || (current.Status != "queued" && current.Status != "running") {
		return workflow.TaskWaitRecoveryCommand{}, err
	}
	scope, found, err := creates.FindExecutionScope(ctx, wid, current.ScopeID)
	if err != nil || !found || scope.Phase != "preview" || scope.CommandKind != workflow.TaskWaitRecoveryKind {
		return workflow.TaskWaitRecoveryCommand{}, err
	}
	return jobs.ReadTaskWaitRecoveryCommand(ctx, wid, scope.RunID, scope.RootJobID)
}

func (g *m1Generator) reconcileWaitRecoveryPreviewTx(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, jobs *workflowstore.Store, graph workflow.DAG, command workflow.TaskWaitRecoveryCommand, revision int64) (bool, error) {
	wid, task := graph.Scope.WorkspaceID, graph.Scope.TaskID
	terms, err := command.Terms()
	if err != nil {
		return false, err
	}
	if terms.IsProduction() || revision != graph.Scope.ProjectRevision {
		return false, kernel.ErrConflict
	}
	current, err := creates.ReadTaskOutcome(ctx, wid, task)
	if err != nil || current.ScopeID != graph.RootJobID || (current.Status != "queued" && current.Status != "running") {
		return false, err
	}
	closed, err := creates.TaskScopeClosed(ctx, wid, graph.RootJobID)
	if err != nil || closed {
		return false, err
	}
	facts, err := jobs.LockExecutionOutcome(ctx, wid, graph.RootJobID)
	if err != nil || facts.Evaluation.Status != "succeeded" {
		return false, err
	}
	if facts.Graph == nil || facts.Graph.ID != graph.ID || facts.Graph.CurrentCycle != graph.CurrentCycle {
		return false, kernel.ErrConflict
	}
	if err := g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), wid, graph.Scope.ProjectID, g.cfg.Clock()); err != nil {
		return false, m1Suspension(err)
	}
	lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
	if err != nil {
		return false, err
	}
	script, err := waitRecoveryPreviewScript(ctx, creates, graph.Scope, lineage[len(lineage)-1].Terms.Source)
	if err != nil {
		return false, err
	}
	frames := make([]creation.StageOutput, 0, len(script.Content.Shots))
	for i, shot := range script.Content.Shots {
		frame, err := waitRecoveryStageOutput(ctx, creates, graph.Scope, lineage, facts.Nodes, m1NodeKey("frame", i), shot.ID, "keyframe")
		if err != nil {
			return false, err
		}
		frames = append(frames, frame.Output)
	}
	_, headErr := creates.ReadDocument(ctx, wid, script.ProjectID, true)
	if headErr != nil && !errors.Is(headErr, kernel.ErrNotFound) {
		return false, headErr
	}
	runs := make([]string, 0, len(lineage))
	for _, link := range lineage {
		runs = append(runs, link.Command.RunID)
	}
	doc, err := creation.AdoptRecoveredStagePreviewTx(ctx, creates, script, frames, runs, graph.Scope.ProjectRevision, g.cfg.Clock())
	if err != nil {
		return false, err
	}
	if doc.ProjectRevision != strconv.FormatInt(revision, 10) {
		return false, kernel.ErrConflict
	}
	if errors.Is(headErr, kernel.ErrNotFound) {
		if err := g.assets.RegisterGeneratedStoryboardDependencies(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), script.CreatorID, wid, script.ProjectID, doc.Content.LicenseRegion, storyboardLicenseReferences(doc.Content)); err != nil {
			return false, err
		}
	}
	return true, nil
}

func waitRecoveryPreviewScript(ctx context.Context, creates *creationstore.Store, scope workflow.DAGScope, source workflow.TaskWaitRecoverySource) (creation.StageOutput, error) {
	script, found, err := creates.FindPublishedStageOutput(ctx, scope.WorkspaceID, source.RootResultID)
	if err != nil {
		return script, err
	}
	if source.CommandKind != "stage_start" || !found || script.Kind != "script" || script.Content == nil || script.JobID != source.RootJobID || script.RunID != source.RunID ||
		script.TaskID != scope.TaskID || script.ProjectID != scope.ProjectID || script.RequestID != scope.RequestID {
		return creation.StageOutput{}, kernel.ErrConflict
	}
	return script, nil
}
