package application

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"dianying.local/backend/internal/workflow"
)

func TestRepairSourceStageRenewsLeaseBeforePublishingDelayedResult(t *testing.T) {
	f, admitted, _ := m1GenerationFixture(t)
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	var initial workflow.LeasedJob
	handler := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
		initial = in.Job
		// Wait for the original database deadline, irrespective of the host's
		// clock. Completion now requires the same fenced lease to be renewed.
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var due bool
			if err := f.db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, in.Job.LeaseUntil).Scan(&due); err != nil {
				return WorkflowStageResult{}, err
			}
			if due {
				break
			}
			select {
			case <-ctx.Done():
				return WorkflowStageResult{}, ctx.Err()
			case <-ticker.C:
			}
		}
		return WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}, nil
	}}
	config := WorkflowWorkerConfig{PollInterval: time.Millisecond, LeaseTTL: time.Second, HeartbeatInterval: 100 * time.Millisecond, DatabaseTimeout: 200 * time.Millisecond, JobTimeout: 10 * time.Second, ShutdownTimeout: time.Second}
	runRepairSourceStage(t, backend, &M1MarketingRuntime{Handlers: []WorkflowStageHandler{handler}}, "stage_start", config)
	var result workflow.JobResult
	var status, owner string
	var fence int64
	err := f.db.QueryRow(`SELECT j.status,r.owner_id::text,r.fence,r.lease_until FROM workflow_jobs j JOIN workflow_runs w ON w.workspace_id=j.workspace_id AND w.id=j.run_id JOIN workflow_job_results r ON r.workspace_id=j.workspace_id AND r.job_id=j.id WHERE w.video_task_id=$1`, admitted.VideoTaskID).Scan(&status, &owner, &fence, &result.LeaseUntil)
	if err != nil || status != "succeeded" || owner != initial.OwnerID || fence != initial.Fence || !result.LeaseUntil.After(initial.LeaseUntil) {
		t.Fatal("delayed stage did not publish under its renewed original lease", status, owner == initial.OwnerID, fence, err)
	}
}
