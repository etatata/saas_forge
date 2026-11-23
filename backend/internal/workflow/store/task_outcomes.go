package workflowstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) ReadExecutionRoot(ctx context.Context, wid, root string) (workflow.ExecutionOutcome, error) {
	var f workflow.ExecutionOutcome
	r := &f.Run
	err := s.tx.QueryRowContext(ctx, `SELECT r.workspace_id::text,r.project_id::text,r.video_task_id::text,r.request_id::text,r.confirmation_id::text,r.billing_unit_id::text,r.id::text,j.id::text,r.workflow_type,r.stage,r.project_revision,r.created_at,j.kind,j.status,j.fence,COALESCE(p.id::text,to_jsonb(r)->>'repair_id',r.confirmation_id::text) FROM workflow_runs r JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=j.workspace_id AND p.job_id=j.id WHERE j.workspace_id=$1 AND j.id=$2 AND (j.kind IN ('stage_start','wait_recovery','marketing_regeneration') OR (j.kind='storyboard_production' AND p.id IS NOT NULL))`, wid, root).Scan(&r.WorkspaceID, &r.ProjectID, &r.VideoTaskID, &r.RequestID, &r.ConfirmationID, &r.UnitID, &r.ID, &r.JobID, &r.WorkflowType, &r.Stage, &r.ProjectRevision, &r.CreatedAt, &f.CommandKind, &f.RootStatus, &f.RootFence, &f.CommandID)
	if err == nil && f.CommandKind == workflow.TaskWaitRecoveryKind {
		err = s.tx.QueryRowContext(ctx, `SELECT expiry_event_id::text FROM workflow_task_wait_recovery_commands WHERE workspace_id=$1 AND run_id=$2 AND root_job_id=$3`, wid, r.ID, root).Scan(&f.CommandID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return f, err
}
func (s *Store) LockExecutionOutcome(ctx context.Context, wid, root string) (workflow.ExecutionOutcome, error) {
	f, err := s.ReadExecutionRoot(ctx, wid, root)
	if err != nil {
		return f, err
	}
	var id string
	if err = s.tx.QueryRowContext(ctx, `SELECT id::text FROM workflow_runs WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, f.Run.ID).Scan(&id); err != nil {
		return f, err
	}
	f, err = s.ReadExecutionRoot(ctx, wid, root)
	if err != nil {
		return f, err
	}
	return s.readExecutionGraph(ctx, f, s.LockDAG)
}

func (s *Store) ReadExecutionOutcome(ctx context.Context, wid, root string) (workflow.ExecutionOutcome, error) {
	f, err := s.ReadExecutionRoot(ctx, wid, root)
	if err != nil {
		return f, err
	}
	return s.readExecutionGraph(ctx, f, s.ReadDAG)
}

func (s *Store) readExecutionGraph(ctx context.Context, f workflow.ExecutionOutcome, loadGraph func(context.Context, string, string) (workflow.DAG, error)) (workflow.ExecutionOutcome, error) {
	wid, root := f.Run.WorkspaceID, f.Run.JobID
	g, found, err := s.FindDAGByRoot(ctx, wid, root)
	if err != nil || !found {
		return f, err
	}
	g, err = loadGraph(ctx, wid, g.ID)
	if err != nil {
		return f, err
	}
	if g.Scope.CommandKind == "storyboard_production" && g.Scope.Production.IsSample() {
		continuation, found, err := s.FindSampleContinuationRelease(ctx, wid, g.Scope.CommandID)
		if err != nil {
			return f, err
		}
		if found {
			if continuation.Source.SampleGraphID != g.ID || continuation.Source.SampleCycle != g.CurrentCycle {
				return f, kernel.ErrConflict
			}
			originalRun := g.Scope.RunID
			g, err = loadGraph(ctx, wid, continuation.GraphID)
			if err != nil {
				return f, err
			}
			if g.Scope.ContinuationID != continuation.ID || g.Scope.RunID != originalRun {
				return f, kernel.ErrConflict
			}
			f.SampleContinuation = &continuation
		}
	}
	f.Graph = &g
	f.Plan, err = s.ReadDAGPlan(ctx, wid, g.ID)
	if err != nil {
		return f, err
	}
	f.Nodes, err = s.ReadDAGNodes(ctx, g, g.CurrentCycle)
	if err != nil {
		return f, err
	}
	f.Evaluation, err = workflow.EvaluateDAG(f.Plan, f.Nodes)
	return f, err
}
func (s *Store) TaskOutcomeSource(ctx context.Context, wid, kind, id string) (workflow.TaskOutcomeSource, error) {
	var e workflow.TaskOutcomeSource
	var err error
	switch kind {
	case "job_result":
		err = s.tx.QueryRowContext(ctx, `SELECT r.video_task_id::text,COALESCE(g.root_job_id::text,j.id::text),COALESCE(g.id::text,''),COALESCE(n.cycle,0) FROM workflow_outbox o JOIN workflow_jobs j ON j.workspace_id=o.workspace_id AND j.id=o.job_id JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=j.workspace_id AND n.job_id=j.id AND n.reused_result_id IS NULL LEFT JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id WHERE o.workspace_id=$1 AND o.id=$2 AND o.kind='job_result'`, wid, id).Scan(&e.TaskID, &e.RootJobID, &e.GraphID, &e.Cycle)
	case "dag_changed":
		err = s.tx.QueryRowContext(ctx, `SELECT r.video_task_id::text,g.root_job_id::text,g.id::text,o.cycle FROM workflow_dag_outbox o JOIN workflow_dags g ON g.workspace_id=o.workspace_id AND g.id=o.graph_id JOIN workflow_runs r ON r.workspace_id=g.workspace_id AND r.id=g.run_id WHERE o.workspace_id=$1 AND o.id=$2`, wid, id).Scan(&e.TaskID, &e.RootJobID, &e.GraphID, &e.Cycle)
	default:
		return e, kernel.ErrInvalid
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return e, err
}

func (s *Store) TaskOutcomeResultSource(ctx context.Context, wid, result string) (workflow.TaskOutcomeSource, error) {
	var e workflow.TaskOutcomeSource
	err := s.tx.QueryRowContext(ctx, `SELECT r.video_task_id::text,g.root_job_id::text,g.id::text,n.cycle FROM workflow_job_results x JOIN workflow_runs r ON r.workspace_id=x.workspace_id AND r.id=x.run_id JOIN workflow_dag_cycle_nodes n ON n.workspace_id=x.workspace_id AND n.job_id=x.job_id AND n.reused_result_id IS NULL JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id WHERE x.workspace_id=$1 AND x.id=$2`, wid, result).Scan(&e.TaskID, &e.RootJobID, &e.GraphID, &e.Cycle)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return e, err
}

// Read the original job/root/cycle metadata, without claiming or locking a job.
func (s *Store) ControlJobScope(ctx context.Context, wid, job string) (workflow.TaskOutcomeSource, error) {
	var f workflow.TaskOutcomeSource
	var continuationID string
	e := s.tx.QueryRowContext(ctx, `SELECT r.video_task_id::text,COALESCE(g.root_job_id::text,j.id::text),COALESCE(g.id::text,''),COALESCE(n.cycle,0),COALESCE(to_jsonb(g)->>'sample_continuation_id',''),root.kind FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=j.workspace_id AND n.job_id=j.id AND n.reused_result_id IS NULL LEFT JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id JOIN workflow_jobs root ON root.workspace_id=j.workspace_id AND root.id=COALESCE(g.root_job_id,j.id) WHERE j.workspace_id=$1 AND j.id=$2 AND (g.id IS NOT NULL OR j.kind IN ('stage_start','storyboard_production','marketing_regeneration'))`, wid, job).Scan(&f.TaskID, &f.RootJobID, &f.GraphID, &f.Cycle, &continuationID, &f.RootKind)
	if errors.Is(e, sql.ErrNoRows) {
		e = kernel.ErrNotFound
	}
	if e != nil || continuationID == "" {
		return f, e
	}
	c, found, err := s.findSampleContinuationGraph(ctx, wid, continuationID, f.GraphID)
	if err != nil {
		return f, err
	}
	if !found || c.Source.TaskID != f.TaskID || c.Source.SampleJobID != f.RootJobID {
		return f, kernel.ErrConflict
	}
	sample, err := s.ReadDAG(ctx, wid, c.Source.SampleGraphID)
	if err != nil {
		return f, err
	}
	if sample.Scope.TaskID != f.TaskID || sample.Scope.CommandID != c.Source.ReleaseID {
		return f, kernel.ErrConflict
	}
	f.RootJobID, f.Cycle = sample.RootJobID, c.TaskCycle(f.Cycle)
	return f, nil
}
func (s *Store) ScopeCurrentCycle(ctx context.Context, wid, root string) (int64, error) {
	graph, found, err := s.FindDAGByRoot(ctx, wid, root)
	if err != nil || !found {
		return 0, err
	}
	if graph.Scope.CommandKind == "storyboard_production" && graph.Scope.Production.IsSample() {
		c, found, err := s.FindSampleContinuationRelease(ctx, wid, graph.Scope.CommandID)
		if err != nil {
			return 0, err
		}
		if found {
			suffix, err := s.ReadDAG(ctx, wid, c.GraphID)
			if err != nil {
				return 0, err
			}
			return c.TaskCycle(suffix.CurrentCycle), nil
		}
	}
	return graph.CurrentCycle, nil
}
