package workflowstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/workflow"
)

// NextTaskCheck reads the earliest unresolved, persisted deferral in the
// selected execution's active graph. It returns no synthetic schedule.
func (s *Store) NextTaskCheck(ctx context.Context, wid, root string, taskCycle int64) (*time.Time, error) {
	var at *time.Time
	err := s.tx.QueryRowContext(ctx, `WITH root_graph AS (
 SELECT id, current_cycle FROM workflow_dags WHERE workspace_id=$1 AND root_job_id=$2
 ), active_graph AS (
 SELECT COALESCE(g.id,r.id) AS id, COALESCE(g.current_cycle,r.current_cycle) AS cycle
 FROM root_graph r
 LEFT JOIN workflow_sample_continuations c ON c.workspace_id=$1 AND c.sample_graph_id=r.id
 LEFT JOIN workflow_dags g ON g.workspace_id=$1 AND g.id=c.graph_id AND g.sample_continuation_id=c.id
 WHERE (c.id IS NULL AND r.current_cycle=$3)
    OR (g.id IS NOT NULL AND (c.document->'Source'->>'SampleCycle')::bigint=r.current_cycle
       AND r.current_cycle+g.current_cycle=$3)
 ), active_jobs AS (
 SELECT $2::uuid AS job_id WHERE $3=0 AND NOT EXISTS (SELECT 1 FROM root_graph)
 UNION
 SELECT n.job_id FROM active_graph g JOIN workflow_dag_cycle_nodes n
  ON n.workspace_id=$1 AND n.graph_id=g.id AND n.cycle=g.cycle
 WHERE n.reused_result_id IS NULL
 )
 SELECT min(d.next_run_at) FROM active_jobs a
 JOIN workflow_jobs j ON j.workspace_id=$1 AND j.id=a.job_id AND j.status='queued'
 JOIN workflow_job_deferrals d ON d.workspace_id=j.workspace_id AND d.run_id=j.run_id
  AND d.job_id=j.id AND d.fence=j.fence AND d.next_run_at=j.next_run_at
 WHERE workflow_dag_job_eligible(j.workspace_id,j.id)`, wid, root, taskCycle).Scan(&at)
	return at, err
}

func (s *Store) FindJobDeferral(ctx context.Context, wid, job string, fence int64) (workflow.JobDeferral, bool, error) {
	var r workflow.JobDeferral
	e := s.tx.QueryRowContext(ctx, `SELECT d.id::text,d.workspace_id::text,d.run_id::text,d.job_id::text,r.video_task_id::text,r.request_id::text,d.owner_id::text,d.fence,d.reason,d.requested_run_at,d.next_run_at,d.created_at,d.lease_until FROM workflow_job_deferrals d JOIN workflow_runs r ON r.workspace_id=d.workspace_id AND r.id=d.run_id WHERE d.workspace_id=$1 AND d.job_id=$2 AND d.fence=$3`, wid, job, fence).Scan(&r.ID, &r.WorkspaceID, &r.RunID, &r.JobID, &r.VideoTaskID, &r.RequestID, &r.OwnerID, &r.Fence, &r.Reason, &r.RequestedRunAt, &r.NextRunAt, &r.CreatedAt, &r.LeaseUntil)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	r.RequestedRunAt = r.RequestedRunAt.UTC()
	r.NextRunAt = r.NextRunAt.UTC()
	r.CreatedAt = r.CreatedAt.UTC()
	r.LeaseUntil = r.LeaseUntil.UTC()
	return r, e == nil, leaseError(e)
}
func (s *Store) InsertJobDeferral(ctx context.Context, r workflow.JobDeferral) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_job_deferrals(id,workspace_id,run_id,job_id,owner_id,fence,reason,requested_run_at,next_run_at,created_at,lease_until) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, r.ID, r.WorkspaceID, r.RunID, r.JobID, r.OwnerID, r.Fence, r.Reason, r.RequestedRunAt, r.NextRunAt, r.CreatedAt, r.LeaseUntil)
	return leaseError(e)
}
func (s *Store) DeferJob(ctx context.Context, p workflow.JobProof, next time.Time) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE workflow_jobs SET status='queued',lease_owner=NULL,lease_until=NULL,next_run_at=$1 WHERE workspace_id=$2 AND id=$3 AND lease_owner=$4 AND fence=$5 AND status='running' AND lease_until>clock_timestamp()`, next, p.WorkspaceID, p.JobID, p.OwnerID, p.Fence)
	return leaseWrite(r, e)
}

var _ workflow.DeferralStore = (*Store)(nil)
