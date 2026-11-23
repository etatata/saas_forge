package application

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	"testing"
	"time"
)

func TestTaskScopedWorkerDoesNotLeaseOtherTasks(t *testing.T) {
	f, admitted, _ := m1GenerationFixture(t)
	ctx := context.Background()
	foreign, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	if _, found, e := foreign.Claim(ctx, kernel.NewID(), routes, time.Minute); e != nil || found {
		t.Fatal("foreign task was leased", found, e)
	}
	own, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, admitted.VideoTaskID)
	if e != nil {
		t.Fatal(e)
	}
	job, found, e := own.Claim(ctx, kernel.NewID(), routes, time.Minute)
	if e != nil || !found || job.VideoTaskID != admitted.VideoTaskID || job.Fence != 1 {
		t.Fatal("scope filter ran after claim", job, found, e)
	}
}
