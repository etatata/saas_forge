package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	"github.com/jackc/pgx/v5/pgconn"
)

func localFailureSnapshot(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := leaseSnapshot(t, db)
	var raw json.RawMessage
	if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY sequence),'[]') FROM creation_task_events t`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	out["creation_task_events"] = string(raw)
	return out
}
func TestLocalJobFailureWriteErrorsRollbackTaskEventResultAndOutbox(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	svc := NewJobResults(f.transactions, f.creation)
	for _, point := range []struct{ table, event, condition string }{{"workflow_job_results", "INSERT", "true"}, {"creation_task_events", "INSERT", `NEW.kind='local_execution_failed'`}, {"workflow_outbox", "INSERT", `NEW.kind='job_result'`}, {"workflow_jobs", "UPDATE", `NEW.status='failed'`}} {
		t.Run(point.table, func(t *testing.T) {
			before := localFailureSnapshot(t, f.db)
			if _, err := f.db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION fail_local_event_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF %s THEN RAISE EXCEPTION 'SYNTHETIC_LOCAL_FAILURE_WRITE'; END IF; RETURN NEW; END $$;CREATE TRIGGER fail_local_event_write BEFORE %s ON %s FOR EACH ROW EXECUTE FUNCTION fail_local_event_write()`, point.condition, point.event, point.table)); err != nil {
				t.Fatal(err)
			}
			out, err := svc.FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"})
			if _, dropErr := f.db.Exec(`DROP TRIGGER fail_local_event_write ON ` + point.table); dropErr != nil {
				t.Fatal(dropErr)
			}
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_LOCAL_FAILURE_WRITE" || out.ID != "" {
				t.Fatal("wrong failure or partial successful receipt", out, err)
			}
			if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
				t.Fatal("failed local execution partially committed")
			}
		})
	}
	if _, err := svc.FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"}); err != nil {
		t.Fatal("retry after complete rollback failed", err)
	}
}
func TestLocalJobFailureRechecksLeaseAfterTaskLockWait(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 2*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	before := localFailureSnapshot(t, f.db)
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM creation_video_tasks WHERE id=$1 FOR UPDATE`, job.VideoTaskID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result workflow.JobResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_INPUT_INVALID"})
		done <- outcome{result, err}
	}()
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
	waitLeaseExpiry(t, ctx, f.db, job.LeaseUntil)
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if !errors.Is(out.err, workflow.ErrLeaseLost) || out.result.ID != "" {
		t.Fatal("expired task lock waiter published local failure", out)
	}
	if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("expired local failure retained partial facts")
	}
}

func TestLocalJobFailureCannotRepurposeGenericFailureOrOldOwner(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx := context.Background()
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	old, found, err := leases.Claim(ctx, identity.NewID(), routes, 250*time.Millisecond)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	waitLeaseExpiry(t, ctx, f.db, old.LeaseUntil)
	current, found, err := leases.Claim(ctx, identity.NewID(), routes, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	in := LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_POLICY_BLOCKED"}
	before := localFailureSnapshot(t, f.db)
	svc := NewJobResults(f.transactions, f.creation)
	if out, err := svc.FailLocally(ctx, old.Proof(), in); !errors.Is(err, workflow.ErrLeaseLost) || out.ID != "" {
		t.Fatal("old owner appended failure", out, err)
	}
	if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("old owner changed task failure history")
	}
	if _, err := leases.Complete(ctx, current.Proof(), workflow.JobCompletion{ID: in.CompletionID, Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	before = localFailureSnapshot(t, f.db)
	if out, err := svc.FailLocally(ctx, current.Proof(), in); !errors.Is(err, identity.ErrConflict) || out.ID != "" {
		t.Fatal("generic failed result gained fabricated local evidence", out, err)
	}
	if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("failed replay fabricated a task event")
	}
}

func TestLocalJobFailureCommitErrorDoesNotReturnOrPublishPartialSuccess(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	before := localFailureSnapshot(t, f.db)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_local_failure_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_LOCAL_FAILURE_COMMIT'; END $$;CREATE CONSTRAINT TRIGGER zzzz_local_failure_commit AFTER INSERT ON creation_task_events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.kind='local_execution_failed') EXECUTE FUNCTION reject_local_failure_commit()`); err != nil {
		t.Fatal(err)
	}
	out, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_DEPENDENCY_UNAVAILABLE"})
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_LOCAL_FAILURE_COMMIT" || out.ID != "" {
		t.Fatal("commit failure leaked successful receipt or wrong error", out, err)
	}
	if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("commit failure retained partial facts")
	}
}

func TestLocalJobFailureRecordsTimeAfterTaskLockWait(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM creation_video_tasks WHERE id=$1 FOR UPDATE`, job.VideoTaskID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result workflow.JobResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"})
		done <- outcome{result, err}
	}()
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
	var releasedAt time.Time
	if err := blocker.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&releasedAt); err != nil {
		t.Fatal(err)
	}
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.err != nil {
		t.Fatal(out.err)
	}
	var recordedAt time.Time
	if err := f.db.QueryRowContext(ctx, `SELECT recorded_at FROM creation_task_events WHERE job_result_id=$1`, out.result.ID).Scan(&recordedAt); err != nil {
		t.Fatal(err)
	}
	if recordedAt.Before(releasedAt) || !out.result.CreatedAt.Before(releasedAt) {
		t.Fatal("recording time was captured before actual task lock wait ended", out.result.CreatedAt, releasedAt, recordedAt)
	}
}
