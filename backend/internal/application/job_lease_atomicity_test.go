package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/jackc/pgx/v5/pgconn"
)

func publicationFixture(t *testing.T) (admissionFixture, *workflow.Leases) {
	t.Helper()
	f, s := leasedJobFixture(t)
	if _, err := f.db.Exec(`CREATE TABLE test_job_publications(id uuid PRIMARY KEY REFERENCES workflow_job_results(id),value text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return f, s
}
func leaseSnapshot(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{"workflow_jobs", "workflow_job_results", "workflow_outbox", "test_job_publications"} {
		var raw json.RawMessage
		if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]') FROM ` + table + ` t`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = string(raw)
	}
	return out
}
func TestJobLeasePublicationExpiryRollsBackResultBusinessFactAndOutbox(t *testing.T) {
	for _, point := range []string{"publication", "outbox"} {
		t.Run(point, func(t *testing.T) {
			f, svc := publicationFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			job, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 2*time.Second)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			before := leaseSnapshot(t, f.db)
			if point == "outbox" {
				if _, err := f.db.Exec(`CREATE FUNCTION slow_result_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.kind='job_result' THEN PERFORM pg_sleep(2.1); END IF; RETURN NEW; END $$;CREATE TRIGGER slow_result_outbox BEFORE INSERT ON workflow_outbox FOR EACH ROW EXECUTE FUNCTION slow_result_outbox()`); err != nil {
					t.Fatal(err)
				}
			}
			published := false
			err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
					if _, err := tx.ExecContext(ctx, `INSERT INTO test_job_publications(id,value) VALUES($1,'synthetic published fact')`, result.ID); err != nil {
						return err
					}
					published = true
					if point == "publication" {
						for {
							var expired bool
							if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, job.LeaseUntil).Scan(&expired); err != nil {
								return err
							}
							if expired {
								return nil
							}
							select {
							case <-ctx.Done():
								return ctx.Err()
							case <-time.After(5 * time.Millisecond):
							}
						}
					}
					return nil
				})
				return err
			})
			if !errors.Is(err, workflow.ErrLeaseLost) || !published {
				t.Fatal("expiry after publication was not rejected", published, err)
			}
			if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
				t.Fatal("expired result transaction partially published")
			}
		})
	}
}

type omittedLeaseResult struct {
	*workflowstore.Store
	omitResult bool
}

func (s omittedLeaseResult) InsertJobResult(ctx context.Context, r workflow.JobResult) error {
	if s.omitResult {
		return nil
	}
	return s.Store.InsertJobResult(ctx, r)
}
func (omittedLeaseResult) AppendJobResult(context.Context, workflow.JobResult, time.Time) error {
	return nil
}
func TestJobLeaseResultCommitRequiresResultAndOutbox(t *testing.T) {
	for _, omitResult := range []bool{false, true} {
		t.Run(fmt.Sprint(omitResult), func(t *testing.T) {
			f, svc := publicationFixture(t)
			ctx := context.Background()
			job, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			before := leaseSnapshot(t, f.db)
			broken := workflow.NewLeases(func(ctx context.Context, fn func(workflow.LeaseStore) error) error {
				return f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					return fn(omittedLeaseResult{Store: workflowstore.New(tx), omitResult: omitResult})
				})
			})
			out, err := broken.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"})
			if err == nil || out.ID != "" {
				t.Fatal("incomplete completion escaped commit", out, err)
			}
			if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
				t.Fatal("incomplete completion changed job or result")
			}
		})
	}
}
func TestJobLeaseResultWriteFailuresRollbackAllFacts(t *testing.T) {
	f, svc := publicationFixture(t)
	ctx := context.Background()
	job, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	for _, point := range []struct{ table, event, condition string }{{"workflow_job_results", "INSERT", "true"}, {"test_job_publications", "INSERT", "true"}, {"workflow_outbox", "INSERT", `NEW.kind='job_result'`}, {"workflow_jobs", "UPDATE", `NEW.status='succeeded'`}} {
		t.Run(point.table, func(t *testing.T) {
			before := leaseSnapshot(t, f.db)
			if _, err := f.db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION job_write_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF %s THEN RAISE EXCEPTION 'SYNTHETIC_JOB_WRITE_FAILURE'; END IF; RETURN NEW; END $$;CREATE TRIGGER job_write_failure BEFORE %s ON %s FOR EACH ROW EXECUTE FUNCTION job_write_failure()`, point.condition, point.event, point.table)); err != nil {
				t.Fatal(err)
			}
			err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
					_, err := tx.ExecContext(ctx, `INSERT INTO test_job_publications(id,value) VALUES($1,'synthetic fact')`, result.ID)
					return err
				})
				return err
			})
			if _, dropErr := f.db.Exec(`DROP TRIGGER job_write_failure ON ` + point.table); dropErr != nil {
				t.Fatal(dropErr)
			}
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_JOB_WRITE_FAILURE" {
				t.Fatal("probe did not reach the intended write failure", err)
			}
			if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
				t.Fatal("failed result transaction partially committed")
			}
		})
	}
	if _, err := svc.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}); err != nil {
		t.Fatal("could not retry after rollback", err)
	}
}

func TestJobLeaseExpiryBeforeFinalGuardCannotPublish(t *testing.T) {
	f, svc := publicationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	job, found, err := svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 3*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	before := leaseSnapshot(t, f.db)
	if _, err := f.db.Exec(`CREATE FUNCTION delay_lease_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(3.1); RETURN NULL; END $$;CREATE CONSTRAINT TRIGGER aaa_lease_commit_delay AFTER INSERT ON workflow_job_results DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION delay_lease_commit()`); err != nil {
		t.Fatal(err)
	}
	out, err := svc.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"})
	if !errors.Is(err, workflow.ErrLeaseLost) || out.ID != "" {
		t.Fatal("commit published after lease expiry", out, err)
	}
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || !strings.Contains(pgerr.Where, "workflow_result_complete") {
		t.Fatal("expiry probe did not reach the deferred commit guard", err)
	}
	if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
		t.Fatal("expired commit partially published job result")
	}
}

func TestJobLeaseAcquisitionAndHeartbeatRejectExpiryBeforeFinalGuard(t *testing.T) {
	for _, operation := range []string{"claim", "heartbeat"} {
		t.Run(operation, func(t *testing.T) {
			f, svc := publicationFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			var prior workflow.LeasedJob
			if operation == "heartbeat" {
				var found bool
				var err error
				prior, found, err = svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 2*time.Second)
				if err != nil || !found {
					t.Fatal(found, err)
				}
			}
			before := leaseSnapshot(t, f.db)
			delay := "0.5"
			if operation == "heartbeat" {
				delay = "3.1"
			}
			if _, err := f.db.Exec(`CREATE FUNCTION delay_live_lease_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(` + delay + `); RETURN NULL; END $$;CREATE CONSTRAINT TRIGGER aaa_active_lease_delay AFTER UPDATE ON workflow_jobs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.status='running') EXECUTE FUNCTION delay_live_lease_commit()`); err != nil {
				t.Fatal(err)
			}
			var out workflow.LeasedJob
			var err error
			var found bool
			if operation == "claim" {
				out, found, err = svc.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 250*time.Millisecond)
			} else {
				out, err = svc.Heartbeat(ctx, prior.Proof(), 3*time.Second)
			}
			if !errors.Is(err, workflow.ErrLeaseLost) || out.JobID != "" || found {
				t.Fatal("committed proof already expired", operation, out, found, err)
			}
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || !strings.Contains(pgerr.Where, "workflow_require_live_lease_commit") {
				t.Fatal("probe did not reach active lease commit guard", err)
			}
			if !reflect.DeepEqual(before, leaseSnapshot(t, f.db)) {
				t.Fatal("expired commit changed active lease")
			}
		})
	}
}
