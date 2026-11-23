package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestLocalJobFailureConstraintsBindExactFailedExecution(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	result, err := leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	draft := f.save(t, "another-local-input", "另一个合成请求", "0")
	other, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "other-local-request"})
	if err != nil {
		t.Fatal(err)
	}
	before := localFailureSnapshot(t, f.db)
	rollback := errors.New("rollback SQL local failure probes")
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		for _, scenario := range []string{"valid_baseline", "task", "request", "job", "result", "fence", "status", "reason", "null_reason", "details", "time"} {
			if _, err := tx.ExecContext(ctx, `SAVEPOINT local_failure_guard`); err != nil {
				return err
			}
			task, request, jobID, resultID, fence, status := job.VideoTaskID, job.RequestID, job.JobID, result.ID, job.Fence, "failed"
			var reason any = "EXECUTION_PREPARATION_FAILED"
			details := "{}"
			recorded := result.CreatedAt
			want := "23503"
			constraint := "creation_local_failure_result_fk"
			switch scenario {
			case "task":
				task = other.VideoTaskID
				constraint = "creation_local_failure_run_fk"
			case "request":
				request = other.RequestID
				constraint = "creation_local_failure_run_fk"
			case "job":
				jobID = identity.NewID()
			case "result":
				resultID = identity.NewID()
			case "fence":
				fence++
			case "status":
				status = "succeeded"
			case "reason":
				reason = "raw private error"
			case "null_reason":
				reason = nil
			case "details":
				details = `{"private":"forbidden"}`
			case "time":
				recorded = recorded.Add(-time.Microsecond)
			}
			switch scenario {
			case "status", "reason", "null_reason", "details", "time":
				want = "23514"
				constraint = "creation_local_failure_shape"
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,request_id,run_id,job_id,job_result_id,job_fence,result_status,reason_code,occurred_at,recorded_at,details) VALUES($1,$2,$3,'local_execution_failed',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, identity.NewID(), job.WorkspaceID, task, request, job.RunID, jobID, resultID, fence, status, reason, result.CreatedAt, recorded, details)
			if scenario == "valid_baseline" {
				if err != nil {
					t.Fatal("baseline was not valid before independent mutations", err)
				}
			} else {
				var pgerr *pgconn.PgError
				if !errors.As(err, &pgerr) || pgerr.Code != want || pgerr.ConstraintName != constraint {
					t.Fatalf("%s did not hit exact expected constraint %s: %v", scenario, constraint, err)
				}
			}
			if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT local_failure_guard`); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT local_failure_guard`); err != nil {
				return err
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) || !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("SQL probes retained fabricated failure evidence", err)
	}
}

func TestLocalJobFailureCannotReferenceSuccessfulResult(t *testing.T) {
	f, leases := publicationFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	result, err := leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"})
	if err != nil {
		t.Fatal(err)
	}
	before := localFailureSnapshot(t, f.db)
	// Every shape field says failed; only the referenced immutable result says
	// succeeded. This must reach the composite result FK, not the shape CHECK.
	_, err = f.db.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,request_id,run_id,job_id,job_result_id,job_fence,result_status,reason_code,occurred_at,recorded_at) VALUES($1,$2,$3,'local_execution_failed',$4,$5,$6,$7,$8,'failed','EXECUTION_INPUT_INVALID',$9,$9)`, identity.NewID(), job.WorkspaceID, job.VideoTaskID, job.RequestID, job.RunID, job.JobID, result.ID, job.Fence, result.CreatedAt)
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "23503" || pgerr.ConstraintName != "creation_local_failure_result_fk" {
		t.Fatal("successful result acquired local failure evidence or wrong guard", err)
	}
	if !reflect.DeepEqual(before, localFailureSnapshot(t, f.db)) {
		t.Fatal("successful result changed by invalid failure evidence")
	}
}
