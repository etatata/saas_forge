package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
)

func TestLocalJobFailurePublishesTaskEventWithFailedResultOnce(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	results := NewJobResults(f.transactions, f.creation)
	in := LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"}
	first, err := results.FailLocally(ctx, job.Proof(), in)
	if err != nil || first.Status != "failed" {
		t.Fatal(first, err)
	}
	if again, err := results.FailLocally(ctx, job.Proof(), in); err != nil || again.ID != first.ID {
		t.Fatal("failure replay lost original result", again, err)
	}
	in.ReasonCode = "EXECUTION_INPUT_INVALID"
	if _, err := results.FailLocally(ctx, job.Proof(), in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("same result changed its local failure reason", err)
	}
	var events, records, outbox int
	var task, request, run, result, reason string
	var occurred, recorded time.Time
	if err := f.db.QueryRow(`SELECT video_task_id::text,request_id::text,run_id::text,job_result_id::text,reason_code,occurred_at,recorded_at FROM creation_task_events WHERE kind='local_execution_failed'`).Scan(&task, &request, &run, &result, &reason, &occurred, &recorded); err != nil {
		t.Fatal(err)
	}
	if task != job.VideoTaskID || request != job.RequestID || run != job.RunID || result != first.ID || reason != "EXECUTION_PREPARATION_FAILED" || !occurred.Equal(first.CreatedAt) || recorded.Before(occurred) {
		t.Fatal("failure lost frozen execution identity or time", task, request, run, result, reason, occurred, recorded)
	}
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_task_events WHERE kind='local_execution_failed'),(SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM workflow_outbox WHERE kind='job_result')`).Scan(&events, &records, &outbox); err != nil || events != 1 || records != 1 || outbox != 1 {
		t.Fatal("duplicate or partial local failure", events, records, outbox, err)
	}
}
