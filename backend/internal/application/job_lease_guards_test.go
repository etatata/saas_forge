package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestJobLeaseNewJobsMustStartQueuedWithoutExecutionProof(t *testing.T) {
	for _, state := range []struct {
		name, status string
		fence        int
		lease        string
	}{
		{"terminal_without_result", "succeeded", 1, "NULL"},
		{"failed_without_result", "failed", 1, "NULL"},
		{"expired_running", "running", 100, "clock_timestamp()-interval '1 second'"},
		{"live_running", "running", 1, "clock_timestamp()+interval '1 minute'"},
		{"queued_with_fence", "queued", 1, "NULL"},
		{"canceled_at_creation", "canceled", 0, "NULL"},
	} {
		t.Run(state.name, func(t *testing.T) {
			f, req, _, _ := confirmationFixture(t)
			ctx := context.Background()
			if err := f.service.billing.Grant(ctx, f.session, f.wid, "new-job-guard-grant", 100); err != nil {
				t.Fatal(err)
			}
			owner := "NULL"
			if state.status == "running" {
				owner = "'" + identity.NewID() + "'::uuid"
			}
			// Alter an otherwise valid INSERT before the production guard runs;
			// each case uses a real unused confirmation, avoiding unique-key errors.
			query := fmt.Sprintf(`CREATE FUNCTION alter_new_job() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.status='%s'; NEW.fence=%d; NEW.lease_owner=%s; NEW.lease_until=%s; RETURN NEW; END $$;CREATE TRIGGER aaa_alter_new_job BEFORE INSERT ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION alter_new_job()`, state.status, state.fence, owner, state.lease)
			if _, err := f.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "invalid-new-job")
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "WORKFLOW_JOB_INITIAL_STATE_INVALID" {
				t.Fatalf("new %s bypassed initial state guard: %v", state.name, err)
			}
			var count int
			if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs)+(SELECT count(*) FROM workflow_jobs)+(SELECT count(*) FROM workflow_job_results)+(SELECT count(*) FROM workflow_outbox)+(SELECT count(*) FROM billing_reservations)`).Scan(&count); err != nil || count != 0 {
				t.Fatal("invalid job INSERT left execution or reservation facts", count, err)
			}
		})
	}
}

func TestJobLeaseDatabaseGuardsRejectStaleWritersAndHistoryRewrite(t *testing.T) {
	f, svc := publicationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	old, found, err := svc.Claim(ctx, identity.NewID(), routes, 250*time.Millisecond)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	waitLeaseExpiry(t, ctx, f.db, old.LeaseUntil)
	current, found, err := svc.Claim(ctx, identity.NewID(), routes, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	before := leaseSnapshot(t, f.db)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		for _, scenario := range []string{"stale_result", "decrease_fence", "jump_fence", "replace_owner", "shorten_lease"} {
			if _, err := tx.ExecContext(ctx, `SAVEPOINT bad_lease`); err != nil {
				t.Fatal(err)
			}
			var err error
			switch scenario {
			case "stale_result":
				_, err = tx.ExecContext(ctx, `INSERT INTO workflow_job_results(id,workspace_id,run_id,job_id,owner_id,fence,status,created_at,lease_until) VALUES($1,$2,$3,$4,$5,$6,'succeeded',clock_timestamp(),$7)`, identity.NewID(), old.WorkspaceID, old.RunID, old.JobID, old.OwnerID, old.Fence, current.LeaseUntil)
			case "decrease_fence":
				_, err = tx.ExecContext(ctx, `UPDATE workflow_jobs SET fence=fence-1 WHERE id=$1`, current.JobID)
			case "jump_fence":
				_, err = tx.ExecContext(ctx, `UPDATE workflow_jobs SET fence=fence+2 WHERE id=$1`, current.JobID)
			case "replace_owner":
				_, err = tx.ExecContext(ctx, `UPDATE workflow_jobs SET lease_owner=$1 WHERE id=$2`, identity.NewID(), current.JobID)
			case "shorten_lease":
				_, err = tx.ExecContext(ctx, `UPDATE workflow_jobs SET lease_until=lease_until-interval '1 second' WHERE id=$1`, current.JobID)
			}
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "WORKFLOW_LEASE_LOST" {
				t.Fatalf("%s bypassed lease guard: %v", scenario, err)
			}
			if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT bad_lease`); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT bad_lease`); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
		t.Fatal("stale SQL probe changed job state")
	}
	result, err := svc.Complete(ctx, current.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	before = leaseSnapshot(t, f.db)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		for _, query := range []string{`UPDATE workflow_job_results SET status='succeeded'`, `DELETE FROM workflow_job_results`, `DELETE FROM workflow_outbox WHERE kind='job_result'`, `TRUNCATE workflow_job_results CASCADE`, `TRUNCATE workflow_outbox CASCADE`} {
			if _, err := tx.ExecContext(ctx, `SAVEPOINT immutable_job`); err != nil {
				t.Fatal(err)
			}
			_, err := tx.ExecContext(ctx, query)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "WORKFLOW_EXECUTION_FACT_IMMUTABLE" {
				t.Fatalf("history rewrite accepted: %s: %v", query, err)
			}
			if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT immutable_job`); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT immutable_job`); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
		t.Fatal("history mutation changed committed result", result.ID)
	}
}
