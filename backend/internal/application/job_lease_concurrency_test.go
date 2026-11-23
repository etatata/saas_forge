package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func waitLeaseExpiry(t *testing.T, ctx context.Context, db *sql.DB, until time.Time) {
	t.Helper()
	for {
		var expired bool
		if err := db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, until).Scan(&expired); err != nil {
			t.Fatal(err)
		}
		if expired {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}
func TestJobLeaseHeartbeatRechecksDatabaseTimeAfterRowWait(t *testing.T) {
	f, svc := leasedJobFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	j, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 2*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM workflow_jobs WHERE id=$1 FOR UPDATE`, j.JobID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := svc.Heartbeat(ctx, j.Proof(), 30*time.Second); result <- err }()
	for {
		var blocked bool
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	waitLeaseExpiry(t, ctx, f.db, j.LeaseUntil)
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("waiting heartbeat revived expired lease", err)
	}
}
func TestJobLeaseMultipleWorkersHaveOneOwnerAndSkipLockedRows(t *testing.T) {
	f, svc := leasedJobFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, found, err := workflow.ClaimJobTx(ctx, workflowstore.New(tx), identity.NewID(), routes, 30*time.Second); err != nil || !found {
		t.Fatal(found, err)
	}
	if _, found, err := svc.Claim(ctx, identity.NewID(), routes, 30*time.Second); err != nil || found {
		t.Fatal("worker did not skip locked candidate", found, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	type result struct {
		job   workflow.LeasedJob
		found bool
		err   error
	}
	results := make(chan result, 16)
	for range 16 {
		go func() {
			worker := workflowstore.NewLeases(f.transactions)
			job, found, err := worker.Claim(ctx, identity.NewID(), routes, 30*time.Second)
			results <- result{job, found, err}
		}()
	}
	winners := 0
	for range 16 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.found {
			winners++
			if r.job.Fence != 1 {
				t.Fatal("rolled-back acquisition advanced fence", r.job)
			}
		}
	}
	if winners != 1 {
		t.Fatal("workers duplicated acquisition", winners)
	}
}
func TestJobLeaseRegisteredPairsCannotBecomeCrossProduct(t *testing.T) {
	_, svc := leasedJobFixture(t)
	ctx := context.Background()
	if _, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "unhandled"}, {WorkflowType: "unhandled", Kind: "stage_start"}}, 30*time.Second); err != nil || found {
		t.Fatal("unregistered workflow/kind pair was claimed", found, err)
	}
	job, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if renewed, err := svc.Heartbeat(ctx, job.Proof(), time.Millisecond); err != nil || !renewed.LeaseUntil.Equal(job.LeaseUntil) {
		t.Fatal("heartbeat shortened committed lease", renewed, err)
	}
}

func TestJobLeaseFinalGuardHoldsOwnershipThroughLaterCommitDelay(t *testing.T) {
	for _, operation := range []string{"claim", "heartbeat", "result"} {
		t.Run(operation, func(t *testing.T) {
			f, svc := leasedJobFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
			var prior workflow.LeasedJob
			if operation != "claim" {
				var found bool
				var err error
				prior, found, err = svc.Claim(ctx, identity.NewID(), routes, 2*time.Second)
				if err != nil || !found {
					t.Fatal(found, err)
				}
			}
			blocker, err := f.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback()
			var pid int
			if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM pg_advisory_xact_lock(882082)`).Scan(&pid); err != nil {
				t.Fatal(err)
			}
			// This trigger sorts AFTER the final lease guard on the same job
			// UPDATE. A later commit delay is allowed; the job lock must remain.
			status := "running"
			if operation == "result" {
				status = "succeeded"
			}
			if _, err := f.db.Exec(fmt.Sprintf(`CREATE FUNCTION hold_after_final_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(882082); RETURN NULL; END $$;CREATE CONSTRAINT TRIGGER zzz_after_final_lease_guard AFTER UPDATE ON workflow_jobs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.status='%s') EXECUTE FUNCTION hold_after_final_guard()`, status)); err != nil {
				t.Fatal(err)
			}
			deadline := make(chan time.Time, 1)
			delayed := workflow.NewLeases(func(ctx context.Context, fn func(workflow.LeaseStore) error) error {
				return workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
					if err := fn(workflowstore.New(tx)); err != nil {
						return err
					}
					var until time.Time
					if err := tx.QueryRowContext(ctx, `SELECT COALESCE(j.lease_until,r.lease_until) FROM workflow_jobs j LEFT JOIN workflow_job_results r ON r.workspace_id=j.workspace_id AND r.job_id=j.id`).Scan(&until); err != nil {
						return err
					}
					deadline <- until
					return nil
				})
			})
			type outcome struct {
				job    workflow.LeasedJob
				result workflow.JobResult
				err    error
			}
			done := make(chan outcome, 1)
			completion := workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}
			go func() {
				var out outcome
				switch operation {
				case "claim":
					var found bool
					out.job, found, out.err = delayed.Claim(ctx, identity.NewID(), routes, 2*time.Second)
					if out.err == nil && !found {
						out.err = errors.New("claim skipped fixture")
					}
				case "heartbeat":
					out.job, out.err = delayed.Heartbeat(ctx, prior.Proof(), 2*time.Second)
				case "result":
					out.result, out.err = delayed.Complete(ctx, prior.Proof(), completion)
				}
				done <- out
			}()
			var until time.Time
			select {
			case until = <-deadline:
			case out := <-done:
				t.Fatal("operation failed before commit barrier", out.err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			for {
				var waiting bool
				if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				if waiting {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(5 * time.Millisecond):
				}
			}
			waitLeaseExpiry(t, ctx, f.db, until)
			if _, found, err := svc.Claim(ctx, identity.NewID(), routes, 30*time.Second); err != nil || found {
				t.Fatal("takeover crossed uncommitted final guard", found, err)
			}
			if err := blocker.Rollback(); err != nil {
				t.Fatal(err)
			}
			out := <-done
			if out.err != nil {
				t.Fatal("valid final guard was treated as a physical commit deadline", out.err)
			}
			if operation == "result" {
				if replay, err := svc.Complete(ctx, prior.Proof(), completion); err != nil || replay.ID != out.result.ID {
					t.Fatal("serialized result receipt lost", replay, err)
				}
				if _, found, err := svc.Claim(ctx, identity.NewID(), routes, 30*time.Second); err != nil || found {
					t.Fatal("terminal result was reclaimed", found, err)
				}
			} else {
				if _, err := svc.Heartbeat(ctx, out.job.Proof(), 30*time.Second); !errors.Is(err, workflow.ErrLeaseLost) {
					t.Fatal("expired returned proof revived", err)
				}
				if _, err := svc.Complete(ctx, out.job.Proof(), completion); !errors.Is(err, workflow.ErrLeaseLost) {
					t.Fatal("expired returned proof published", err)
				}
				next, found, err := svc.Claim(ctx, identity.NewID(), routes, 30*time.Second)
				if err != nil || !found || next.Fence != out.job.Fence+1 {
					t.Fatal("post-commit takeover failed", next, found, err)
				}
			}
		})
	}
}
