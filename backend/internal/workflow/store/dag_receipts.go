package workflowstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) ReadDAGResultEvent(ctx context.Context, wid, id string) (workflow.DAGResultEvent, error) {
	var e workflow.DAGResultEvent
	err := s.tx.QueryRowContext(ctx, `SELECT o.workspace_id::text,n.graph_id::text,o.run_id::text,o.job_id::text,o.id::text,n.cycle FROM workflow_outbox o JOIN workflow_dag_cycle_nodes n ON n.workspace_id=o.workspace_id AND n.job_id=o.job_id AND n.reused_result_id IS NULL WHERE o.workspace_id=$1 AND o.id=$2 AND o.kind='job_result'`, wid, id).Scan(&e.WorkspaceID, &e.GraphID, &e.RunID, &e.JobID, &e.ID, &e.Cycle)
	if errors.Is(err, sql.ErrNoRows) {
		return e, kernel.ErrNotFound
	}
	return e, err
}
func (s *Store) FindDAGInbox(ctx context.Context, e workflow.DAGResultEvent) (string, bool, error) {
	var outcome string
	err := s.tx.QueryRowContext(ctx, `SELECT outcome FROM workflow_dag_inbox WHERE workspace_id=$1 AND graph_id=$2 AND cycle=$3 AND event_id=$4`, e.WorkspaceID, e.GraphID, e.Cycle, e.ID).Scan(&outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return outcome, err == nil, err
}
func (s *Store) InsertDAGInbox(ctx context.Context, e workflow.DAGResultEvent, outcome string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_inbox(workspace_id,graph_id,cycle,run_id,job_id,event_id,outcome,processed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, e.WorkspaceID, e.GraphID, e.Cycle, e.RunID, e.JobID, e.ID, outcome, at)
	return err
}
func (s *Store) FindDAGRecovery(ctx context.Context, in workflow.DAGRecoveryRequest) (workflow.DAGRecoveryReceipt, bool, error) {
	var r workflow.DAGRecoveryReceipt
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,graph_id::text,action_id::text,actor_id::text,source_cycle,target_cycle,created_at FROM workflow_dag_recoveries WHERE workspace_id=$1 AND graph_id=$2 AND action_id=$3`, in.WorkspaceID, in.GraphID, in.ActionID).Scan(&r.WorkspaceID, &r.GraphID, &r.ActionID, &r.ActorID, &r.SourceCycle, &r.TargetCycle, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, err == nil, err
}
func (s *Store) InsertDAGRecovery(ctx context.Context, r workflow.DAGRecoveryReceipt) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_recoveries(workspace_id,graph_id,action_id,actor_id,source_cycle,target_cycle,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, r.WorkspaceID, r.GraphID, r.ActionID, r.ActorID, r.SourceCycle, r.TargetCycle, r.CreatedAt)
	return err
}
func (s *Store) DAGCheckpointOrigin(ctx context.Context, r workflow.JobResult) (workflow.DAGCheckpointOrigin, error) {
	var o workflow.DAGCheckpointOrigin
	var graph string
	err := s.tx.QueryRowContext(ctx, `SELECT n.graph_id::text,n.cycle,d.node_key,d.kind,d.input_digest,d.spec_digest FROM workflow_dag_cycle_nodes n JOIN workflow_dag_nodes d ON d.workspace_id=n.workspace_id AND d.graph_id=n.graph_id AND d.node_key=n.node_key JOIN workflow_job_results r ON r.workspace_id=n.workspace_id AND r.job_id=n.job_id WHERE n.workspace_id=$1 AND n.job_id=$2 AND r.id=$3 AND r.fence=$4 AND r.status='succeeded' AND n.reused_result_id IS NULL`, r.WorkspaceID, r.JobID, r.ID, r.Fence).Scan(&graph, &o.Cycle, &o.Node.Key, &o.Node.Kind, &o.Node.InputDigest, &o.Node.SpecDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return o, kernel.ErrNotFound
	}
	if err != nil {
		return o, err
	}
	o.Graph, err = s.ReadDAG(ctx, r.WorkspaceID, graph)
	return o, err
}
func (s *Store) FindDAGCheckpoint(ctx context.Context, wid, id string) (workflow.DAGCheckpoint, bool, error) {
	var c workflow.DAGCheckpoint
	err := s.tx.QueryRowContext(ctx, `SELECT result_id::text,input_digest,spec_digest,output_digest FROM workflow_dag_checkpoints WHERE workspace_id=$1 AND result_id=$2`, wid, id).Scan(&c.ResultID, &c.InputDigest, &c.SpecDigest, &c.OutputDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// LocateDAGCheckpoint resolves an exact published result to its original node,
// even when the graph head has advanced to another cycle.
func (s *Store) LocateDAGCheckpoint(ctx context.Context, wid, job, result, digest string) (string, string, error) {
	var graph, node string
	err := s.tx.QueryRowContext(ctx, `SELECT graph_id::text,node_key FROM workflow_dag_checkpoints
 WHERE workspace_id=$1 AND job_id=$2 AND result_id=$3 AND output_digest=$4`, wid, job, result, digest).Scan(&graph, &node)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrConflict
	}
	return graph, node, err
}
func (s *Store) InsertDAGCheckpoint(ctx context.Context, o workflow.DAGCheckpointOrigin, r workflow.JobResult, c workflow.DAGCheckpoint, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_checkpoints(workspace_id,graph_id,cycle,node_key,run_id,job_id,result_id,fence,input_digest,spec_digest,output_digest,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, r.WorkspaceID, o.Graph.ID, o.Cycle, o.Node.Key, r.RunID, r.JobID, r.ID, r.Fence, c.InputDigest, c.SpecDigest, c.OutputDigest, at)
	return err
}

// PendingDAGEvents is a local consumer's bounded discovery query. It does not
// mark the shared source outbox as globally processed.
func (s *Store) PendingDAGEvents(ctx context.Context, limit int) ([]workflow.DAGResultEvent, error) {
	if limit < 1 || limit > 100 {
		return nil, kernel.ErrInvalid
	}
	out := []workflow.DAGResultEvent{}
	rows, err := s.tx.QueryContext(ctx, `SELECT o.workspace_id::text,n.graph_id::text,o.run_id::text,o.job_id::text,o.id::text,n.cycle FROM workflow_outbox o JOIN workflow_dag_cycle_nodes n ON n.workspace_id=o.workspace_id AND n.job_id=o.job_id AND n.reused_result_id IS NULL WHERE o.kind='job_result' AND NOT EXISTS(SELECT 1 FROM workflow_dag_inbox i WHERE i.workspace_id=n.workspace_id AND i.graph_id=n.graph_id AND i.cycle=n.cycle AND i.event_id=o.id) ORDER BY o.occurred_at,o.id LIMIT $1`, limit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e workflow.DAGResultEvent
		if err := rows.Scan(&e.WorkspaceID, &e.GraphID, &e.RunID, &e.JobID, &e.ID, &e.Cycle); err != nil {
			return out, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *Store) DAGScopesForSweep(ctx context.Context, afterID string, limit int) ([]workflow.DAG, error) {
	if limit < 1 || limit > 100 {
		return nil, kernel.ErrInvalid
	}
	out := []workflow.DAG{}
	rows, err := s.tx.QueryContext(ctx, `SELECT g.workspace_id::text,g.id::text FROM workflow_dags g JOIN workflow_dag_cycles c ON c.workspace_id=g.workspace_id AND c.graph_id=g.id AND c.cycle=g.current_cycle WHERE c.status IN ('queued','running') AND ($1='' OR g.id::text>$1) ORDER BY g.id LIMIT $2`, afterID, limit)
	if err != nil {
		return out, err
	}
	var refs [][2]string
	for rows.Next() {
		var ref [2]string
		if err := rows.Scan(&ref[0], &ref[1]); err != nil {
			rows.Close()
			return out, err
		}
		refs = append(refs, ref)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	for _, ref := range refs {
		g, err := s.ReadDAG(ctx, ref[0], ref[1])
		if err != nil {
			return out, err
		}
		out = append(out, g)
	}
	return out, nil
}

var _ workflow.DAGStore = (*Store)(nil)
