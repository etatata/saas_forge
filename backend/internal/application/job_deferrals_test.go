package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func claimDeferralFixture(t *testing.T, ttl time.Duration) (admissionFixture, *workflow.Leases, workflow.LeasedJob) {
	t.Helper()
	f, leases := leasedJobFixture(t)
	j, found, e := leases.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, ttl)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	return f, leases, j
}

func TestJobDeferralPersistsFutureCheckAndNewFenceWithoutResultOrCost(t *testing.T) {
	f, leases, job := claimDeferralFixture(t, 5*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before, e := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if e != nil {
		t.Fatal(e)
	}
	var until time.Time
	if e = f.db.QueryRow(`SELECT clock_timestamp()+interval '250 milliseconds'`).Scan(&until); e != nil {
		t.Fatal(e)
	}
	in := workflow.JobDeferralInput{ID: kernel.NewID(), Reason: "external_wait", NextRunAt: until}
	r, e := leases.Defer(ctx, job.Proof(), in)
	if e != nil {
		t.Fatal("persist wait", e)
	}
	if replay, e := leases.Defer(ctx, job.Proof(), in); e != nil || replay != r {
		t.Fatal("original wait replay failed", replay, e)
	}
	var blank bool
	var results, attempts int
	if e = f.db.QueryRow(`SELECT status='queued' AND lease_owner IS NULL AND lease_until IS NULL AND fence=$2 AND next_run_at=$3,(SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM ai_attempts) FROM workflow_jobs WHERE id=$1`, job.JobID, job.Fence, r.NextRunAt).Scan(&blank, &results, &attempts); e != nil || !blank || results != 0 || attempts != 0 {
		t.Fatal("wait created result or held a lease", blank, results, attempts, e)
	}
	if _, found, e := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Second); e != nil || found {
		t.Fatal("future check claimed early", found, e)
	}
	for {
		var due bool
		if e = f.db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, r.NextRunAt).Scan(&due); e != nil {
			t.Fatal(e)
		}
		if due {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	next, found, e := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Second)
	if e != nil || !found || next.JobID != job.JobID || next.RunID != job.RunID || next.VideoTaskID != job.VideoTaskID || next.Fence != job.Fence+1 {
		t.Fatal("wait created replacement work", next, found, e)
	}
	if _, e = leases.Heartbeat(ctx, job.Proof(), time.Second); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("old owner renewed", e)
	}
	if _, e = leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("old owner published", e)
	}
	if _, e = leases.Defer(ctx, job.Proof(), in); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("old owner changed wait", e)
	}
	after, e := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if e != nil || after != before {
		t.Fatal("wait changed merchant money", before, after, e)
	}
}

func TestMarketingTaskStatusReportsOnlyCurrentDeferredCheck(t *testing.T) {
	f, leases, job := claimDeferralFixture(t, time.Minute)
	ctx := context.Background()
	get := func() MarketingTaskStatus {
		t.Helper()
		out, err := f.service.ReadMarketingTaskStatus(ctx, f.session, f.wid, f.project, job.VideoTaskID)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if status := get(); status.NextCheckAt != nil {
		t.Fatal("an active lease was presented as a scheduled check", status)
	}
	var until time.Time
	if err := f.db.QueryRow(`SELECT clock_timestamp()+interval '5 seconds'`).Scan(&until); err != nil {
		t.Fatal(err)
	}
	receipt, err := leases.Defer(ctx, job.Proof(), workflow.JobDeferralInput{ID: kernel.NewID(), Reason: "external_wait", NextRunAt: until})
	if err != nil {
		t.Fatal(err)
	}
	status := get()
	if status.NextCheckAt == nil || !status.NextCheckAt.Equal(receipt.NextRunAt) || status.DeadlineAt != nil {
		t.Fatal("scheduled check did not match the original deferred job", status)
	}
}

func TestJobDeferralCannotCommitAfterLeaseExpires(t *testing.T) {
	f, _, job := claimDeferralFixture(t, 250*time.Millisecond)
	ctx := context.Background()
	tx, e := f.db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	_, e = workflow.DeferJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobDeferralInput{ID: kernel.NewID(), Reason: "reconciling", NextRunAt: time.Now().Add(time.Second)})
	if e != nil {
		t.Fatal("write live wait", e)
	}
	if _, e = tx.Exec(`SELECT pg_sleep(0.3)`); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e == nil {
		t.Fatal("expired lease committed its queued wait")
	}
	var count int
	var status string
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_deferrals),status FROM workflow_jobs WHERE id=$1`, job.JobID).Scan(&count, &status); e != nil || count != 0 || status != "running" {
		t.Fatal("failed wait partially committed", count, status, e)
	}
}

func TestJobDeferralRejectsRawScheduleChangesAndImmutableReceiptMutation(t *testing.T) {
	f, leases, job := claimDeferralFixture(t, 5*time.Second)
	if _, e := f.db.Exec(`UPDATE workflow_jobs SET status='queued',lease_owner=NULL,lease_until=NULL,next_run_at=clock_timestamp()+interval '1 minute' WHERE id=$1`, job.JobID); e == nil {
		t.Fatal("raw release bypassed wait receipt")
	}
	in := workflow.JobDeferralInput{ID: kernel.NewID(), Reason: "account_wait", NextRunAt: time.Now().Add(time.Minute)}
	if _, e := leases.Defer(context.Background(), job.Proof(), in); e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{`UPDATE workflow_job_deferrals SET reason=reason`, `DELETE FROM workflow_job_deferrals`, `TRUNCATE workflow_job_deferrals CASCADE`, `UPDATE workflow_jobs SET next_run_at=next_run_at+interval '1 hour' WHERE fence>0`} {
		if _, e := f.db.Exec(q); e == nil {
			t.Fatal("deferred source changed", q)
		}
	}
	in.Reason = "reconciling"
	if _, e := leases.Defer(context.Background(), job.Proof(), in); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("wait action payload rewritten", e)
	}
}

func TestJobDeferralReceiptWithoutMatchingQueuedTransitionRollsBack(t *testing.T) {
	f, _, job := claimDeferralFixture(t, 5*time.Second)
	_, e := f.db.Exec(`WITH moment AS MATERIALIZED (SELECT clock_timestamp() AS at) INSERT INTO workflow_job_deferrals(id,workspace_id,run_id,job_id,owner_id,fence,reason,requested_run_at,next_run_at,created_at,lease_until) SELECT $1,j.workspace_id,j.run_id,j.id,j.lease_owner,j.fence,'external_wait',moment.at+interval '1 minute',moment.at+interval '1 minute',moment.at,j.lease_until FROM workflow_jobs j CROSS JOIN moment WHERE j.id=$2`, kernel.NewID(), job.JobID)
	if e == nil {
		t.Fatal("standalone wait proof committed without releasing same job")
	}
}

func TestJobDeferralRechecksTimeAfterActualRowLockWait(t *testing.T) {
	f, _, job := claimDeferralFixture(t, 300*time.Millisecond)
	ctx, first, second, pid1, pid2 := attemptTransactionPair(t, f)
	if _, e := workflowstore.New(first).LockJob(ctx, f.wid, job.JobID); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := workflow.DeferJobTx(ctx, workflowstore.New(second), job.Proof(), workflow.JobDeferralInput{ID: kernel.NewID(), Reason: "external_wait", NextRunAt: time.Now().Add(time.Second)})
		done <- e
	}()
	waitAttemptTransactionLock(t, ctx, f, pid1, pid2, false)
	if _, e := first.ExecContext(ctx, `SELECT pg_sleep(0.35)`); e != nil {
		t.Fatal(e)
	}
	if e := first.Commit(); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-done:
		if !errors.Is(e, workflow.ErrLeaseLost) {
			t.Fatal("row wait revived expired lease", e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if e := second.Rollback(); e != nil {
		t.Fatal(e)
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM workflow_job_deferrals`).Scan(&count); e != nil || count != 0 {
		t.Fatal("expired lock wait left receipt", count, e)
	}
}

func TestJobDeferralBackendPreservesIdentityAndDeniesPrivateInputAfterWaiting(t *testing.T) {
	f, _, job := claimDeferralFixture(t, 5*time.Second)
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	deferred, ok := backend.(WorkflowDeferralBackend)
	if !ok {
		t.Fatal("actual backend cannot defer")
	}
	wait := WorkflowStageDeferral{Until: time.Now().Add(time.Minute), Reason: "external_wait"}
	for _, kind := range []string{"request", "task", "run", "workflow", "owner"} {
		bad := job
		switch kind {
		case "request":
			bad.RequestID = kernel.NewID()
		case "task":
			bad.VideoTaskID = kernel.NewID()
		case "run":
			bad.RunID = kernel.NewID()
		case "workflow":
			bad.WorkflowType = "other"
		case "owner":
			bad.OwnerID = kernel.NewID()
		}
		if e := deferred.Defer(context.Background(), bad, kernel.NewID(), wait); e == nil {
			t.Fatal("foreign identity deferred original job", kind)
		}
	}
	id := kernel.NewID()
	if e := deferred.Defer(context.Background(), job, id, wait); e != nil {
		t.Fatal(e)
	}
	if e := deferred.Defer(context.Background(), job, id, wait); e != nil {
		t.Fatal("exact backend wait could not replay", e)
	}
	if input, e := backend.Load(context.Background(), job); !errors.Is(e, workflow.ErrLeaseLost) || input.Request.Prompt != "" {
		t.Fatal("queued receipt retained private input access", e)
	}
}

func TestJobDeferralDirectCompletionCannotMixWaitAndTechnicalResult(t *testing.T) {
	f, _, job := claimDeferralFixture(t, 5*time.Second)
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	published := false
	e := backend.Complete(context.Background(), job, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Deferral: &WorkflowStageDeferral{Until: time.Now().Add(time.Minute), Reason: "external_wait"}, Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { published = true; return nil }})
	if !errors.Is(e, kernel.ErrInvalid) || published {
		t.Fatal("direct backend accepted contradictory wait/result", published, e)
	}
}
