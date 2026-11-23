package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) ReadExecutionCommand(ctx context.Context, j workflow.LeasedJob) (workflow.ExecutionCommand, error) {
	var out workflow.ExecutionCommand
	if err := s.tx.QueryRowContext(ctx, `SELECT project_id::text,COALESCE(to_jsonb(r)->>'repair_id','') FROM workflow_runs r WHERE workspace_id=$1 AND id=$2 AND video_task_id=$3 AND request_id=$4`, j.WorkspaceID, j.RunID, j.VideoTaskID, j.RequestID).Scan(&out.ProjectID, &out.RepairID); err != nil {
		return out, err
	}
	if j.Kind == workflow.TaskWaitRecoveryKind {
		return s.readTaskWaitRecoveryExecutionCommand(ctx, j, j.JobID, out)
	}
	if j.Kind == workflow.SampleContinuationCommand {
		graph, found, err := s.FindDAGByRoot(ctx, j.WorkspaceID, j.JobID)
		if err != nil {
			return out, err
		}
		if !found || graph.Scope.CommandKind != workflow.SampleContinuationCommand {
			return out, kernel.ErrConflict
		}
		out.GraphID, out.Cycle = graph.ID, graph.CurrentCycle
		return s.readSampleContinuationCommand(ctx, j, graph.RootJobID, graph.Scope.ContinuationID, out)
	}
	root := j.JobID
	if j.Kind != "stage_start" && j.Kind != "storyboard_production" && j.Kind != workflow.MarketingRegenerationKind {
		var node workflow.DAGNodeSpec
		var parents []byte
		var continuation string
		err := s.tx.QueryRowContext(ctx, `SELECT g.id::text,c.cycle,g.root_job_id::text,n.node_key,n.kind,n.input_digest,n.spec_digest,COALESCE((SELECT jsonb_agg(e.upstream_key ORDER BY e.upstream_key) FROM workflow_dag_edges e WHERE e.workspace_id=n.workspace_id AND e.graph_id=n.graph_id AND e.node_key=n.node_key),'[]'),COALESCE(to_jsonb(g)->>'sample_continuation_id','') FROM workflow_dag_cycle_nodes c JOIN workflow_dags g ON g.workspace_id=c.workspace_id AND g.id=c.graph_id AND g.current_cycle=c.cycle JOIN workflow_dag_nodes n ON n.workspace_id=c.workspace_id AND n.graph_id=c.graph_id AND n.node_key=c.node_key WHERE c.workspace_id=$1 AND c.run_id=$2 AND c.job_id=$3 AND c.reused_result_id IS NULL`, j.WorkspaceID, j.RunID, j.JobID).Scan(&out.GraphID, &out.Cycle, &root, &node.Key, &node.Kind, &node.InputDigest, &node.SpecDigest, &parents, &continuation)
		if errors.Is(err, sql.ErrNoRows) {
			return workflow.ExecutionCommand{}, kernel.ErrConflict
		}
		if err != nil {
			return workflow.ExecutionCommand{}, err
		}
		if err := json.Unmarshal(parents, &node.Parents); err != nil {
			return workflow.ExecutionCommand{}, err
		}
		out.Node = &node
		if continuation != "" {
			return s.readSampleContinuationCommand(ctx, j, root, continuation, out)
		}
	}
	switch j.Kind {
	case workflow.TaskWaitRecoveryKeyframe, workflow.TaskWaitRecoveryVideo, workflow.TaskWaitRecoveryCompose:
		if out.Node == nil || out.Node.Kind != j.Kind {
			return workflow.ExecutionCommand{}, kernel.ErrConflict
		}
		return s.readTaskWaitRecoveryExecutionCommand(ctx, j, root, out)
	}
	if out.RepairID != "" {
		c, found, e := s.FindPlatformRepairRun(ctx, j.WorkspaceID, out.RepairID)
		if e != nil {
			return out, e
		}
		if !found || c.Run.ID != j.RunID || c.Run.JobID != root {
			return out, kernel.ErrConflict
		}
		out.Storyboard = append(json.RawMessage(nil), c.Snapshot...)
		return out, nil
	}
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT snapshot,to_jsonb(p)->'production_scope' FROM workflow_storyboard_releases p WHERE workspace_id=$1 AND run_id=$2 AND job_id=$3`, j.WorkspaceID, j.RunID, root).Scan(&raw, (*productionScopeScanner)(&out.Production))
	if errors.Is(err, sql.ErrNoRows) {
		if j.Kind == "storyboard_production" {
			return workflow.ExecutionCommand{}, kernel.ErrConflict
		}
		return out, nil
	}
	if err != nil {
		return workflow.ExecutionCommand{}, err
	}
	out.Storyboard = append(json.RawMessage(nil), raw...)
	return out, nil
}

// StartJob identifies the immutable first stage of this run. It does not claim
// a lease or authorize execution; application gates do that independently.
func (s *Store) StartJob(ctx context.Context, wid, run string) (string, error) {
	var id string
	e := s.tx.QueryRowContext(ctx, `SELECT id::text FROM workflow_jobs WHERE workspace_id=$1 AND run_id=$2 AND job_key='stage_start' AND kind='stage_start'`, wid, run).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", kernel.ErrNotFound
	}
	return id, e
}
