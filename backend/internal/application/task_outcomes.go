package application

import (
	"context"
	"database/sql"
	"regexp"
	"slices"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// TaskOutcomeTrigger names a durable source event. Empty means a trusted
// periodic sweep. It is an internal worker port, not an HTTP input.
// The registered caller must hold current request authorization, workspace and
// license gates in this transaction before invoking this reconciliation.
type TaskOutcomeTrigger struct{ Kind, ID string }

func (s *Service) ReconcileTaskOutcomeTx(ctx context.Context, tx *sql.Tx, wid, task string, source TaskOutcomeTrigger) (creation.TaskOutcome, error) {
	return s.reconcileTaskOutcomeTx(ctx, tx, wid, task, source, true)
}

func (s *Service) reconcileTaskOutcomeTx(ctx context.Context, tx *sql.Tx, wid, task string, source TaskOutcomeTrigger, trackWaits bool) (creation.TaskOutcome, error) {
	return s.reconcileTaskOutcomeWithPreviewTx(ctx, tx, wid, task, source, trackWaits, "", 0)
}

func (s *Service) reconcileTaskOutcomeWithPreviewTx(ctx context.Context, tx *sql.Tx, wid, task string, source TaskOutcomeTrigger, trackWaits bool, adoptedPreviewScope string, adoptedPreviewCycle int64) (creation.TaskOutcome, error) {
	if s == nil {
		return creation.TaskOutcome{}, creation.ErrUnavailable
	}
	return reconcileTaskOutcomeWithPreviewTx(ctx, tx, s.creation, wid, task, source, trackWaits, adoptedPreviewScope, adoptedPreviewCycle)
}

func reconcileTaskOutcomeWithPreviewTx(ctx context.Context, tx *sql.Tx, create *creation.Service, wid, task string, source TaskOutcomeTrigger, trackWaits bool, adoptedPreviewScope string, adoptedPreviewCycle int64) (creation.TaskOutcome, error) {
	if create == nil || tx == nil {
		return creation.TaskOutcome{}, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, task) || (source.Kind == "") != (source.ID == "") {
		return creation.TaskOutcome{}, kernel.ErrInvalid
	}
	switch source.Kind {
	case "", "job_result", "dag_changed", "technical":
	default:
		return creation.TaskOutcome{}, kernel.ErrInvalid
	}
	tasks := creationstore.New(tx, creationstore.References{})
	jobs := workflowstore.New(tx)
	current, err := tasks.ReadTaskOutcome(ctx, wid, task)
	if err != nil {
		return current, err
	}
	if _, _, err = create.LoadProject(ctx, tasks, wid, current.ProjectID, true); err != nil {
		return creation.TaskOutcome{}, err
	}
	current, err = tasks.ReadTaskOutcome(ctx, wid, task)
	if err != nil {
		return current, err
	}
	if current.ScopeID == "" {
		return current, nil
	} // Legacy history is not guessed.
	scope, found, err := tasks.FindExecutionScope(ctx, wid, current.ScopeID)
	if err != nil {
		return current, err
	}
	if !found {
		return current, kernel.ErrConflict
	}
	facts, err := jobs.LockExecutionOutcome(ctx, wid, scope.RootJobID)
	if err != nil {
		return current, err
	}
	cycle := facts.TaskCycle()
	if source.Kind != "" || source.ID != "" {
		if !resourceIDForOutcome(source.ID) {
			return current, kernel.ErrInvalid
		}
		var event workflow.TaskOutcomeSource
		if source.Kind == "technical" {
			result, e := mediastore.New(tx).TaskOutcomeTechnicalResult(ctx, wid, source.ID)
			if e != nil {
				return current, e
			}
			event, err = jobs.TaskOutcomeResultSource(ctx, wid, result)
		} else {
			event, err = jobs.TaskOutcomeSource(ctx, wid, source.Kind, source.ID)
		}
		if err != nil {
			return current, err
		}
		if event.TaskID != task {
			return current, kernel.ErrConflict
		}
		previous, _, seen, e := tasks.FindTaskOutcomeInbox(ctx, wid, source.Kind, source.ID)
		if e != nil {
			return current, e
		}
		if seen {
			if previous != task {
				return current, kernel.ErrConflict
			}
			return current, nil
		}
		stale := event.RootJobID != scope.RootJobID || (event.Cycle != cycle && !(event.Cycle == 0 && cycle == 1))
		if facts.SampleContinuation != nil {
			stale = event.GraphID != facts.Graph.ID || event.RootJobID != facts.Graph.RootJobID || event.Cycle != facts.Graph.CurrentCycle
		}
		if stale {
			return current, tasks.InsertTaskOutcomeInbox(ctx, wid, task, source.Kind, source.ID, "stale")
		}
	}
	f := creation.TaskExecutionFacts{Phase: scope.Phase, RootStatus: facts.RootStatus, Cycle: cycle, WorkStarted: facts.RootFence > 0}
	if facts.Graph != nil {
		f.ExecutionStatus = facts.Evaluation.Status
	}
	// Only the authorized adoption transaction can first announce a recovered preview.
	if scope.Phase == "preview" && scope.CommandKind == workflow.TaskWaitRecoveryKind && f.ExecutionStatus == "succeeded" &&
		!(current.Status == "awaiting_confirmation" && current.Cycle == cycle) &&
		!(adoptedPreviewScope == scope.RootJobID && adoptedPreviewCycle == cycle) {
		f.ExecutionStatus = "running"
	}
	if final, found, e := tasks.FindFinalTaskOutput(ctx, wid, scope.RootJobID, cycle); e != nil {
		return current, e
	} else if found {
		f.FinalSelected = true
		f.TechnicalState, err = taskFinalTechnicalState(ctx, tx, scope, facts, final)
		if err != nil {
			return current, err
		}
	}
	out, err := creation.RecordTaskOutcomeTx(ctx, tasks, scope, f)
	if err != nil {
		return out, err
	}
	if trackWaits && out.Kind != "batch_parent" {
		if err := recordSampleWaitIfReady(ctx, tx, tasks, jobs, out, facts); err != nil {
			return out, err
		}
	}
	if trackWaits && out.Revision != current.Revision && out.Kind != "batch_parent" {
		var wait creation.TaskWaitKind
		switch {
		case f.Phase == "preview" && out.Status == "awaiting_confirmation":
			wait = creation.WaitForStoryboard
		case out.Status == "failed":
			partial, err := taskWaitHasPartialOutput(ctx, tx, jobs, facts)
			if err != nil {
				return out, err
			}
			if partial {
				wait = creation.WaitForRecovery
			}
		}
		if wait != "" {
			if err := recordTaskWaitTx(ctx, tx, tasks, wid, task, wait); err != nil {
				return out, err
			}
		}
	}
	if source.Kind != "" {
		err = tasks.InsertTaskOutcomeInbox(ctx, wid, task, source.Kind, source.ID, "applied")
	}
	return out, err
}

func taskWaitHasPartialOutput(ctx context.Context, tx *sql.Tx, jobs *workflowstore.Store, facts workflow.ExecutionOutcome) (bool, error) {
	if c := facts.SampleContinuation; c != nil && len(c.Source.Reused) != 0 {
		return true, nil
	}
	if slices.ContainsFunc(facts.Nodes, func(n workflow.DAGNodeFact) bool { return n.State == "succeeded" && n.Checkpoint != nil }) {
		return true, nil
	}
	if facts.Graph != nil && facts.CommandKind == workflow.MarketingRegenerationKind {
		record, found, err := findRegenerationScope(ctx, tx, facts.Run.WorkspaceID, facts.Run.JobID, facts.CommandKind)
		// A single-frame scope has no other successful node. It still has
		// the previously completed preview recorded by the authorization.
		return found && record.TaskID == facts.Run.VideoTaskID && record.Kind == billing.RegenerateKeyframe, err
	}
	if facts.Graph == nil || facts.Graph.Scope.CommandKind != workflow.TaskWaitRecoveryKind {
		return false, nil
	}
	graph := facts.Graph
	command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, graph.Scope.WorkspaceID, graph.Scope.RunID, graph.RootJobID)
	if err != nil {
		return false, err
	}
	terms, err := command.Terms()
	if err != nil {
		return false, err
	}
	lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
	if err != nil {
		return false, err
	}
	for _, link := range lineage {
		if link.Terms.Storyboard == nil && slices.ContainsFunc(link.Terms.Source.Nodes, func(n workflow.TaskWaitRecoveryNode) bool {
			return n.State == "succeeded" && n.Checkpoint != nil
		}) {
			return true, nil
		}
	}
	return false, nil
}

var taskOutcomeID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func resourceIDForOutcome(ids ...string) bool {
	for _, id := range ids {
		if !taskOutcomeID.MatchString(id) {
			return false
		}
	}
	return true
}

func registerTaskExecutionTx(ctx context.Context, tx *sql.Tx, wid, root, phase string) error {
	facts, err := workflowstore.New(tx).ReadExecutionRoot(ctx, wid, root)
	if err != nil {
		return err
	}
	r := facts.Run
	_, err = creation.RegisterTaskExecutionTx(ctx, creationstore.New(tx, creationstore.References{}), creation.ExecutionScope{WorkspaceID: wid, TaskID: r.VideoTaskID, ProjectID: r.ProjectID, RequestID: r.RequestID, RunID: r.ID, RootJobID: r.JobID, CommandKind: facts.CommandKind, CommandID: facts.CommandID, Phase: phase})
	return err
}

func taskFinalTechnicalState(ctx context.Context, tx *sql.Tx, scope creation.ExecutionScope, facts workflow.ExecutionOutcome, final creation.FinalTaskOutput) (string, error) {
	if facts.Graph == nil {
		return "pending", nil
	}
	m := mediastore.New(tx)
	view, err := media.ReadWorkVersionTx(ctx, m, scope.WorkspaceID, final.WorkVersionID)
	if err != nil {
		return "", err
	}
	v := view.Version
	o := view.Output
	if o == nil || !v.AllowsFinal() || v.TaskID != scope.TaskID || v.RunID != scope.RunID || v.GraphID != facts.Graph.ID || final.ResultID != o.ResultID {
		return "", kernel.ErrConflict
	}
	var effective string
	for _, n := range facts.Nodes {
		if n.Key == v.NodeKey && n.JobState == "succeeded" && n.Checkpoint != nil && n.Checkpoint.OutputDigest == o.File.SHA256 {
			if final.Cycle != facts.TaskCycle() && (n.ReusedResultID == "" || n.ReusedResultID != o.ResultID) {
				continue
			}
			effective = n.ResultID
		}
	}
	if effective == "" {
		return "pending", nil
	}
	event, found, err := m.FindTechnicalAssessment(ctx, scope.WorkspaceID, effective)
	if err != nil {
		return "", err
	}
	if !found {
		return "pending", nil
	}
	head, found, err := m.FindAssessmentHead(ctx, scope.WorkspaceID, v.ID, media.TechnicalStream)
	if err != nil {
		return "", err
	}
	if !found || head.EventID != event.ID || event.Input.WorkVersionID != v.ID || event.Input.FileID != o.File.FileID || event.Input.FileVersionID != o.File.VersionID || event.Input.FileSHA256 != o.File.SHA256 {
		return "pending", nil
	}
	return head.State, nil
}

// DeclareFinalTaskOutputTx is called only by the registered final composition
// publisher inside its live result transaction, after exact output and technical
// evidence publication. It neither locks the project/task nor updates status.
func DeclareFinalTaskOutputTx(ctx context.Context, tx *sql.Tx, r workflow.JobResult, version string) error {
	pub, err := workflow.PublishingCompositionTx(ctx, workflowstore.New(tx), r)
	if err != nil {
		return err
	}
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, r.WorkspaceID, pub.Command.GraphID)
	if err != nil {
		return err
	}
	root, cycle := graph.RootJobID, pub.Command.Cycle
	if c := pub.Command.SampleContinuation; c != nil {
		original, err := jobs.ReadDAG(ctx, r.WorkspaceID, c.Source.SampleGraphID)
		if err != nil {
			return err
		}
		if graph.Scope.ContinuationID != c.ID || original.Scope.CommandID != c.Source.ReleaseID || original.Scope.RunID != r.RunID || original.CurrentCycle != c.Source.SampleCycle {
			return kernel.ErrConflict
		}
		root, cycle = original.RootJobID, c.TaskCycle(cycle)
	}
	tasks := creationstore.New(tx, creationstore.References{})
	scope, found, err := tasks.FindExecutionScope(ctx, r.WorkspaceID, root)
	if err != nil {
		return err
	}
	if !found || scope.Phase != "production" || scope.TaskID != r.VideoTaskID || scope.RunID != r.RunID {
		return kernel.ErrConflict
	}
	view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), r.WorkspaceID, version)
	if err != nil {
		return err
	}
	if view.Output == nil || !view.Version.AllowsFinal() || view.Version.GraphID != graph.ID || view.Version.NodeKey != pub.Command.Node.Key {
		return kernel.ErrConflict
	}
	if err := workflow.RequireDAGCheckpointReceiptTx(ctx, workflowstore.New(tx), r.WorkspaceID, r.ID, view.Output.File.SHA256); err != nil {
		return err
	}
	event, found, err := mediastore.New(tx).FindTechnicalAssessment(ctx, r.WorkspaceID, r.ID)
	if err != nil {
		return err
	}
	if !found || event.Input.WorkVersionID != version || event.Input.State != "succeeded" || event.Input.FileSHA256 != view.Output.File.SHA256 {
		return kernel.ErrConflict
	}
	if old, found, err := tasks.FindFinalTaskOutput(ctx, r.WorkspaceID, root, cycle); err != nil {
		return err
	} else if found && old.Cycle == cycle {
		if old.WorkVersionID != version {
			return kernel.ErrConflict
		}
		return nil
	}
	return tasks.InsertFinalTaskOutput(ctx, creation.FinalTaskOutput{WorkspaceID: r.WorkspaceID, ScopeID: root, WorkVersionID: version, ResultID: view.Output.ResultID, Cycle: cycle})
}
