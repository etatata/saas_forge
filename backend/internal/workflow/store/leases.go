package workflowstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	"github.com/jackc/pgx/v5/pgconn"
)

type LeaseTransactions interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}

func NewLeases(auth LeaseTransactions) *workflow.Leases {
	if auth == nil {
		return workflow.NewLeases(nil)
	}
	return workflow.NewLeases(func(ctx context.Context, fn func(workflow.LeaseStore) error) error {
		return WithinLeaseTx(ctx, auth, func(tx *sql.Tx) error { return fn(New(tx)) })
	}).WithDeferralTransactions(func(ctx context.Context, fn func(workflow.DeferralStore) error) error {
		return WithinLeaseTx(ctx, auth, func(tx *sql.Tx) error { return fn(New(tx)) })
	})
}

// WithinLeaseTx also maps deferred commit-time lease rejection for application
// use cases publishing other domain facts in this same result transaction.
func WithinLeaseTx(ctx context.Context, auth LeaseTransactions, fn func(*sql.Tx) error) error {
	if auth == nil {
		return workflow.ErrLeasingUnavailable
	}
	if fn == nil {
		return kernel.ErrInvalid
	}
	return leaseError(auth.WithinTx(ctx, fn))
}

const leaseColumns = `j.workspace_id::text,j.run_id::text,j.id::text,r.video_task_id::text,r.request_id::text,r.workflow_type,r.stage,j.kind,j.lease_owner::text,j.fence,j.lease_until,j.status,r.status,j.next_run_at,j.schema_version,r.schema_version`

func scanLease(row *sql.Row) (workflow.LeaseFact, error) {
	var f workflow.LeaseFact
	var owner sql.NullString
	var until sql.NullTime
	err := row.Scan(&f.Job.WorkspaceID, &f.Job.RunID, &f.Job.JobID, &f.Job.VideoTaskID, &f.Job.RequestID, &f.Job.WorkflowType, &f.Job.Stage, &f.Job.Kind, &owner, &f.Job.Fence, &until, &f.Status, &f.RunStatus, &f.NextRunAt, &f.JobSchema, &f.RunSchema)
	f.Job.OwnerID = owner.String
	if until.Valid {
		f.Job.LeaseUntil = until.Time.UTC()
	}
	f.NextRunAt = f.NextRunAt.UTC()
	return f, err
}
func (s *Store) LockNextJob(ctx context.Context, routes []workflow.JobRoute) (workflow.LeaseFact, bool, error) {
	workflows, kinds := []string{}, []string{}
	for _, r := range routes {
		workflows = append(workflows, r.WorkflowType)
		kinds = append(kinds, r.Kind)
	}
	f, err := scanLease(s.tx.QueryRowContext(ctx, `SELECT `+leaseColumns+` FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id JOIN unnest($1::text[],$2::text[]) AS supported(workflow_type,job_kind) ON supported.workflow_type=r.workflow_type AND supported.job_kind=j.kind WHERE ($3='' OR (j.workspace_id::text=$3 AND r.video_task_id::text=$4)) AND j.schema_version=1 AND r.schema_version=1 AND r.status IN ('queued','running') AND workflow_dag_job_eligible(j.workspace_id,j.id) AND j.fence<9223372036854775807 AND j.next_run_at<=clock_timestamp() AND (j.status='queued' OR (j.status='running' AND j.lease_until<=clock_timestamp())) ORDER BY j.next_run_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, workflows, kinds, s.claimWorkspace, s.claimTask))
	if errors.Is(err, sql.ErrNoRows) {
		return f, false, nil
	}
	return f, err == nil, err
}
func (s *Store) LockJob(ctx context.Context, wid, id string) (workflow.LeaseFact, error) {
	f, err := scanLease(s.tx.QueryRowContext(ctx, `SELECT `+leaseColumns+` FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id WHERE j.workspace_id=$1 AND j.id=$2 FOR UPDATE OF j`, wid, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, workflow.ErrLeaseLost
	}
	return f, err
}
func (s *Store) DBNow(ctx context.Context) (time.Time, error) {
	var now time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now.UTC(), err
}
func leaseWrite(result sql.Result, err error) error {
	if err != nil {
		return leaseError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return workflow.ErrLeaseLost
	}
	return nil
}
func leaseError(err error) error {
	if err == nil || errors.Is(err, workflow.ErrLeaseLost) {
		return err
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "P0001" && pgerr.Message == "WORKFLOW_LEASE_LOST" {
		return fmt.Errorf("%w: %w", workflow.ErrLeaseLost, err)
	}
	return err
}
func (s *Store) AcquireJob(ctx context.Context, previous int64, j workflow.LeasedJob) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE workflow_jobs SET status='running',lease_owner=$1,lease_until=$2,fence=$3 WHERE workspace_id=$4 AND id=$5 AND fence=$6 AND $2>clock_timestamp() AND next_run_at<=clock_timestamp() AND (status='queued' OR (status='running' AND lease_until<=clock_timestamp()))`, j.OwnerID, j.LeaseUntil, j.Fence, j.WorkspaceID, j.JobID, previous)
	return leaseWrite(result, err)
}
func (s *Store) RenewJob(ctx context.Context, j workflow.LeasedJob) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE workflow_jobs SET lease_until=$1 WHERE workspace_id=$2 AND id=$3 AND lease_owner=$4 AND fence=$5 AND status='running' AND lease_until>clock_timestamp()`, j.LeaseUntil, j.WorkspaceID, j.JobID, j.OwnerID, j.Fence)
	return leaseWrite(result, err)
}
func (s *Store) FindJobResult(ctx context.Context, wid, job string) (workflow.JobResult, bool, error) {
	var out workflow.JobResult
	err := s.tx.QueryRowContext(ctx, `SELECT c.id::text,c.workspace_id::text,c.run_id::text,c.job_id::text,r.video_task_id::text,r.request_id::text,c.owner_id::text,c.fence,c.status,c.created_at,c.lease_until FROM workflow_job_results c JOIN workflow_runs r ON r.workspace_id=c.workspace_id AND r.id=c.run_id WHERE c.workspace_id=$1 AND c.job_id=$2`, wid, job).Scan(&out.ID, &out.WorkspaceID, &out.RunID, &out.JobID, &out.VideoTaskID, &out.RequestID, &out.OwnerID, &out.Fence, &out.Status, &out.CreatedAt, &out.LeaseUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.CreatedAt = out.CreatedAt.UTC()
	out.LeaseUntil = out.LeaseUntil.UTC()
	return out, err == nil, err
}
func (s *Store) InsertJobResult(ctx context.Context, r workflow.JobResult) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_job_results(id,workspace_id,run_id,job_id,owner_id,fence,status,created_at,lease_until) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, r.ID, r.WorkspaceID, r.RunID, r.JobID, r.OwnerID, r.Fence, r.Status, r.CreatedAt, r.LeaseUntil)
	return leaseWrite(result, err)
}
func (s *Store) AppendJobResult(ctx context.Context, r workflow.JobResult, at time.Time) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_outbox(id,workspace_id,run_id,job_id,kind,job_fence,job_result_id,occurred_at) VALUES($1,$2,$3,$4,'job_result',$5,$6,$7)`, kernel.NewID(), r.WorkspaceID, r.RunID, r.JobID, r.Fence, r.ID, at)
	return leaseWrite(result, err)
}
func (s *Store) FinishJob(ctx context.Context, p workflow.JobProof, status string) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE workflow_jobs SET status=$1,lease_owner=NULL,lease_until=NULL WHERE workspace_id=$2 AND id=$3 AND lease_owner=$4 AND fence=$5 AND status='running' AND lease_until>clock_timestamp()`, status, p.WorkspaceID, p.JobID, p.OwnerID, p.Fence)
	return leaseWrite(result, err)
}

var _ workflow.LeaseStore = (*Store)(nil)
var _ workflow.ExecutionIdentityStore = (*Store)(nil)
var _ workflow.DeferralStore = (*Store)(nil)

func NewTaskLeases(auth LeaseTransactions, wid, task string) *workflow.Leases {
	if auth == nil {
		return workflow.NewLeases(nil)
	}
	return workflow.NewLeases(func(ctx context.Context, fn func(workflow.LeaseStore) error) error {
		return WithinLeaseTx(ctx, auth, func(tx *sql.Tx) error { return fn(NewTaskScoped(tx, wid, task)) })
	}).WithDeferralTransactions(func(ctx context.Context, fn func(workflow.DeferralStore) error) error {
		return WithinLeaseTx(ctx, auth, func(tx *sql.Tx) error { return fn(NewTaskScoped(tx, wid, task)) })
	})
}
