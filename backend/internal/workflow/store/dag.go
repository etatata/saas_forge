package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

const dagColumns = `g.id::text,g.workspace_id::text,g.run_id::text,r.project_id::text,r.video_task_id::text,r.request_id::text,r.confirmation_id::text,r.billing_unit_id::text,COALESCE((p.snapshot->>'projectRevision')::bigint,r.project_revision),anchor.kind,COALESCE(p.id::text,to_jsonb(r)->>'repair_id',r.confirmation_id::text),COALESCE(p.document_revision::text,r.project_revision::text),COALESCE(p.document_digest,''),g.root_job_id::text,g.root_result_id::text,g.root_fence,g.plan_digest,g.node_count,g.edge_count,g.current_cycle,g.revision,g.created_at,r.status,to_jsonb(p)->'production_scope',COALESCE(to_jsonb(g)->>'sample_continuation_id','')`
const dagFrom = ` FROM workflow_dags g JOIN workflow_runs r ON r.workspace_id=g.workspace_id AND r.id=g.run_id JOIN workflow_jobs anchor ON anchor.workspace_id=g.workspace_id AND anchor.id=g.root_job_id LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=g.workspace_id AND p.job_id=g.root_job_id`

func (s *Store) scanDAG(ctx context.Context, row *sql.Row) (workflow.DAG, error) {
	var g workflow.DAG
	a := &g.Scope
	err := row.Scan(&g.ID, &a.WorkspaceID, &a.RunID, &a.ProjectID, &a.TaskID, &a.RequestID, &a.ConfirmationID, &a.UnitID, &a.ProjectRevision, &a.CommandKind, &a.CommandID, &a.CommandRevision, &a.CommandDigest, &g.RootJobID, &g.RootResultID, &g.RootFence, &g.PlanDigest, &g.NodeCount, &g.EdgeCount, &g.CurrentCycle, &g.Revision, &g.CreatedAt, &g.RunStatus, (*productionScopeScanner)(&a.Production), &a.ContinuationID)
	if errors.Is(err, sql.ErrNoRows) {
		return g, kernel.ErrNotFound
	}
	g.CreatedAt = g.CreatedAt.UTC()
	if err == nil {
		err = s.hydratePlatformRepairDAGScope(ctx, &g.Scope, g.RootJobID)
	}
	if err == nil {
		err = s.hydrateSampleContinuationScope(ctx, &g)
	}
	if err == nil && a.CommandKind == workflow.TaskWaitRecoveryKind {
		err = s.hydrateTaskWaitRecoveryScope(ctx, a, g.RootJobID)
	}
	return g, err
}
func (s *Store) ReadDAG(ctx context.Context, wid, id string) (workflow.DAG, error) {
	return s.scanDAG(ctx, s.tx.QueryRowContext(ctx, `SELECT `+dagColumns+dagFrom+` WHERE g.workspace_id=$1 AND g.id=$2`, wid, id))
}
func (s *Store) FindDAGByRoot(ctx context.Context, wid, root string) (workflow.DAG, bool, error) {
	g, err := s.scanDAG(ctx, s.tx.QueryRowContext(ctx, `SELECT `+dagColumns+dagFrom+` WHERE g.workspace_id=$1 AND g.root_job_id=$2`, wid, root))
	if errors.Is(err, kernel.ErrNotFound) {
		return g, false, nil
	}
	return g, err == nil, err
}
func (s *Store) LockDAG(ctx context.Context, wid, id string) (workflow.DAG, error) {
	g, err := s.ReadDAG(ctx, wid, id)
	if err != nil {
		return g, err
	}
	var run string
	if err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM workflow_runs WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, g.Scope.RunID).Scan(&run); err != nil {
		return g, err
	}
	return s.scanDAG(ctx, s.tx.QueryRowContext(ctx, `SELECT `+dagColumns+dagFrom+` WHERE g.workspace_id=$1 AND g.id=$2 FOR UPDATE OF g`, wid, id))
}
func (s *Store) ReadDAGAnchor(ctx context.Context, wid, id string) (workflow.DAGAnchor, error) {
	var a workflow.DAGAnchor
	r := &a.Result
	p := &a.Scope
	err := s.tx.QueryRowContext(ctx, `SELECT x.id::text,x.workspace_id::text,x.run_id::text,x.job_id::text,r.video_task_id::text,r.request_id::text,x.owner_id::text,x.fence,x.status,x.created_at,x.lease_until,j.kind,r.project_id::text,r.confirmation_id::text,r.billing_unit_id::text,COALESCE((p.snapshot->>'projectRevision')::bigint,r.project_revision),COALESCE(p.id::text,to_jsonb(r)->>'repair_id',r.confirmation_id::text),COALESCE(p.document_revision::text,r.project_revision::text),COALESCE(p.document_digest,''),to_jsonb(p)->'production_scope' FROM workflow_job_results x JOIN workflow_jobs j ON j.workspace_id=x.workspace_id AND j.id=x.job_id JOIN workflow_runs r ON r.workspace_id=x.workspace_id AND r.id=x.run_id LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=j.workspace_id AND p.job_id=j.id WHERE x.workspace_id=$1 AND x.id=$2 AND (j.kind IN ('stage_start','wait_recovery','marketing_regeneration') OR (j.kind='storyboard_production' AND p.id IS NOT NULL))`, wid, id).Scan(&r.ID, &r.WorkspaceID, &r.RunID, &r.JobID, &r.VideoTaskID, &r.RequestID, &r.OwnerID, &r.Fence, &r.Status, &r.CreatedAt, &r.LeaseUntil, &a.Kind, &p.ProjectID, &p.ConfirmationID, &p.UnitID, &p.ProjectRevision, &p.CommandID, &p.CommandRevision, &p.CommandDigest, (*productionScopeScanner)(&p.Production))
	if errors.Is(err, sql.ErrNoRows) {
		return a, kernel.ErrNotFound
	}
	r.CreatedAt = r.CreatedAt.UTC()
	r.LeaseUntil = r.LeaseUntil.UTC()
	p.CommandKind = a.Kind
	p.WorkspaceID = r.WorkspaceID
	p.RunID = r.RunID
	p.TaskID = r.VideoTaskID
	p.RequestID = r.RequestID
	if err == nil {
		err = s.hydratePlatformRepairDAGScope(ctx, p, r.JobID)
	}
	if err == nil && a.Kind == workflow.TaskWaitRecoveryKind {
		err = s.hydrateTaskWaitRecoveryScope(ctx, p, r.JobID)
	}
	return a, err
}
func (s *Store) InsertDAG(ctx context.Context, g workflow.DAG) error {
	if g.Scope.ContinuationID != "" {
		_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dags(id,workspace_id,run_id,root_job_id,root_result_id,root_fence,plan_digest,node_count,edge_count,current_cycle,revision,created_at,sample_continuation_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,1,1,$10,$11)`, g.ID, g.Scope.WorkspaceID, g.Scope.RunID, g.RootJobID, g.RootResultID, g.RootFence, g.PlanDigest, g.NodeCount, g.EdgeCount, g.CreatedAt, g.Scope.ContinuationID)
		return err
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dags(id,workspace_id,run_id,root_job_id,root_result_id,root_fence,plan_digest,node_count,edge_count,current_cycle,revision,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,1,1,$10)`, g.ID, g.Scope.WorkspaceID, g.Scope.RunID, g.RootJobID, g.RootResultID, g.RootFence, g.PlanDigest, g.NodeCount, g.EdgeCount, g.CreatedAt)
	return err
}
func (s *Store) InsertDAGPlan(ctx context.Context, g workflow.DAG, p workflow.DAGPlan) error {
	for _, n := range p.Nodes {
		if _, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_nodes(workspace_id,graph_id,node_key,kind,input_digest,spec_digest) VALUES($1,$2,$3,$4,$5,$6)`, g.Scope.WorkspaceID, g.ID, n.Key, n.Kind, n.InputDigest, n.SpecDigest); err != nil {
			return err
		}
	}
	for _, n := range p.Nodes {
		for _, parent := range n.Parents {
			if _, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_edges(workspace_id,graph_id,node_key,upstream_key) VALUES($1,$2,$3,$4)`, g.Scope.WorkspaceID, g.ID, n.Key, parent); err != nil {
				return err
			}
		}
	}
	return nil
}
func (s *Store) InsertDAGCycle(ctx context.Context, g workflow.DAG, num, source int64, at time.Time) error {
	var previous any
	if source > 0 {
		previous = source
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_cycles(workspace_id,graph_id,cycle,source_cycle,status,created_at) VALUES($1,$2,$3,$4,'queued',$5)`, g.Scope.WorkspaceID, g.ID, num, previous, at)
	return err
}
func (s *Store) InsertDAGJob(ctx context.Context, g workflow.DAG, cycle int64, n workflow.DAGNodeSpec, id string, at time.Time) error {
	key := "dag:" + g.ID + ":" + strconv.FormatInt(cycle, 10) + ":" + n.Key
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_jobs(id,workspace_id,run_id,job_key,kind,created_at,next_run_at) VALUES($1,$2,$3,$4,$5,$6,$6)`, id, g.Scope.WorkspaceID, g.Scope.RunID, key, n.Kind, at)
	return err
}
func (s *Store) InsertDAGCycleNode(ctx context.Context, g workflow.DAG, cycle int64, n workflow.DAGNodeSpec, f workflow.DAGNodeFact) error {
	var reused any
	if f.ReusedResultID != "" {
		reused = f.ReusedResultID
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,run_id,node_key,kind,job_id,reused_result_id,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, g.Scope.WorkspaceID, g.ID, cycle, g.Scope.RunID, n.Key, n.Kind, f.JobID, reused, f.State)
	return err
}
func (s *Store) ReadDAGPlan(ctx context.Context, wid, id string) (workflow.DAGPlan, error) {
	p := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{}}
	rows, err := s.tx.QueryContext(ctx, `SELECT n.node_key,n.kind,n.input_digest,n.spec_digest,COALESCE((SELECT jsonb_agg(e.upstream_key ORDER BY e.upstream_key) FROM workflow_dag_edges e WHERE e.workspace_id=n.workspace_id AND e.graph_id=n.graph_id AND e.node_key=n.node_key),'[]') FROM workflow_dag_nodes n WHERE n.workspace_id=$1 AND n.graph_id=$2 ORDER BY n.node_key`, wid, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var n workflow.DAGNodeSpec
		var parents []byte
		if err := rows.Scan(&n.Key, &n.Kind, &n.InputDigest, &n.SpecDigest, &parents); err != nil {
			return p, err
		}
		if err := json.Unmarshal(parents, &n.Parents); err != nil {
			return p, err
		}
		p.Nodes = append(p.Nodes, n)
	}
	return p, rows.Err()
}
func (s *Store) ReadDAGCycleStatus(ctx context.Context, g workflow.DAG, cycle int64) (string, error) {
	var state string
	err := s.tx.QueryRowContext(ctx, `SELECT status FROM workflow_dag_cycles WHERE workspace_id=$1 AND graph_id=$2 AND cycle=$3`, g.Scope.WorkspaceID, g.ID, cycle).Scan(&state)
	return state, err
}
func (s *Store) ReadDAGNodes(ctx context.Context, g workflow.DAG, cycle int64) ([]workflow.DAGNodeFact, error) {
	out := []workflow.DAGNodeFact{}
	rows, err := s.tx.QueryContext(ctx, `SELECT n.node_key,n.job_id::text,n.state,j.status,COALESCE(r.id::text,''),COALESCE(n.reused_result_id::text,''),c.result_id::text,c.input_digest,c.spec_digest,c.output_digest FROM workflow_dag_cycle_nodes n JOIN workflow_jobs j ON j.workspace_id=n.workspace_id AND j.id=n.job_id LEFT JOIN workflow_job_results r ON r.workspace_id=j.workspace_id AND r.job_id=j.id LEFT JOIN workflow_dag_checkpoints c ON c.workspace_id=r.workspace_id AND c.result_id=r.id WHERE n.workspace_id=$1 AND n.graph_id=$2 AND n.cycle=$3 ORDER BY n.node_key`, g.Scope.WorkspaceID, g.ID, cycle)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var n workflow.DAGNodeFact
		var id, input, spec, output sql.NullString
		if err := rows.Scan(&n.Key, &n.JobID, &n.State, &n.JobState, &n.ResultID, &n.ReusedResultID, &id, &input, &spec, &output); err != nil {
			return out, err
		}
		if id.Valid {
			n.Checkpoint = &workflow.DAGCheckpoint{ResultID: id.String, InputDigest: input.String, SpecDigest: spec.String, OutputDigest: output.String}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
func dagWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Store) SetDAGNodeState(ctx context.Context, g workflow.DAG, cycle int64, key, state string) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_dag_cycle_nodes SET state=$1 WHERE workspace_id=$2 AND graph_id=$3 AND cycle=$4 AND node_key=$5`, state, g.Scope.WorkspaceID, g.ID, cycle, key)
	return dagWrite(r, e)
}
func (s *Store) CloseDAGDependency(ctx context.Context, g workflow.DAG, cycle int64, n workflow.DAGNodeFact, parent, state string, at time.Time) error {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_dependency_closures(workspace_id,graph_id,cycle,node_key,job_id,upstream_key,upstream_state,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, g.Scope.WorkspaceID, g.ID, cycle, n.Key, n.JobID, parent, state, at); err != nil {
		return err
	}
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_jobs SET status='dependency_failed' WHERE workspace_id=$1 AND id=$2 AND status='queued' AND fence=0`, g.Scope.WorkspaceID, n.JobID)
	return dagWrite(r, e)
}
func (s *Store) SetDAGCycleStatus(ctx context.Context, g workflow.DAG, cycle int64, status string) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_dag_cycles SET status=$1 WHERE workspace_id=$2 AND graph_id=$3 AND cycle=$4`, status, g.Scope.WorkspaceID, g.ID, cycle)
	return dagWrite(r, e)
}
func (s *Store) UpdateDAGHead(ctx context.Context, g workflow.DAG, cycle, revision int64) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_dags SET current_cycle=$1,revision=$2 WHERE workspace_id=$3 AND id=$4 AND current_cycle=$5 AND revision=$6`, cycle, revision, g.Scope.WorkspaceID, g.ID, g.CurrentCycle, g.Revision)
	return dagWrite(r, e)
}
func (s *Store) ReactivateDAGRun(ctx context.Context, g workflow.DAG) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_runs r SET status='queued' WHERE r.workspace_id=$1 AND r.id=$2 AND r.status IN ('failed','canceled') AND NOT EXISTS(SELECT 1 FROM workflow_jobs j WHERE j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.status IN ('queued','running'))`, g.Scope.WorkspaceID, g.Scope.RunID)
	return dagWrite(r, e)
}
func (s *Store) AppendDAGChanged(ctx context.Context, g workflow.DAG, kind string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_dag_outbox(id,workspace_id,graph_id,cycle,revision,kind,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, kernel.NewID(), g.Scope.WorkspaceID, g.ID, g.CurrentCycle, g.Revision, kind, at)
	return err
}

// TaskDAGs is a bounded maintenance sweep for the explicitly configured task.
// It neither moves another consumer's cursor nor guesses a new graph scope.
func (s *Store) TaskDAGs(ctx context.Context, wid, task string) ([]workflow.DAG, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT g.id::text FROM workflow_dags g JOIN workflow_runs r ON r.workspace_id=g.workspace_id AND r.id=g.run_id WHERE g.workspace_id=$1 AND r.video_task_id=$2 ORDER BY g.created_at,g.id LIMIT 1000`, wid, task)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []workflow.DAG{}
	for _, id := range ids {
		g, e := s.ReadDAG(ctx, wid, id)
		if e != nil {
			return nil, e
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) hydratePlatformRepairDAGScope(ctx context.Context, p *workflow.DAGScope, root string) error {
	if p.CommandKind != "stage_start" || p.CommandID == p.ConfirmationID {
		return nil
	}
	c, found, e := s.FindPlatformRepairRun(ctx, p.WorkspaceID, p.CommandID)
	if e != nil {
		return e
	}
	if !found || c.Run.ID != p.RunID || c.Run.JobID != root || c.Run.VideoTaskID != p.TaskID || c.Run.RequestID != p.RequestID || c.Run.UnitID != p.UnitID || c.Run.ConfirmationID != p.ConfirmationID || c.Run.ProjectRevision != p.ProjectRevision {
		return kernel.ErrConflict
	}
	p.CommandRevision = "1"
	p.CommandDigest = c.Digest
	return nil
}
