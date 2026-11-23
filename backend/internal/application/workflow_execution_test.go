package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
)

type workflowClaimStub struct {
	WorkflowExecutionBackend
	claim func([]workflow.JobRoute) (workflow.LeasedJob, bool, error)
}

func (b workflowClaimStub) Claim(_ context.Context, _ string, routes []workflow.JobRoute, _ time.Duration) (workflow.LeasedJob, bool, error) {
	return b.claim(routes)
}

func TestM1CompositionAccountingRetryChecksRecoveryRoute(t *testing.T) {
	var tried []string
	base := workflowClaimStub{claim: func(routes []workflow.JobRoute) (workflow.LeasedJob, bool, error) {
		for _, route := range routes {
			tried = append(tried, route.Kind)
			if route.Kind == workflow.TaskWaitRecoveryCompose {
				return workflow.LeasedJob{Kind: route.Kind}, true, nil
			}
		}
		return workflow.LeasedJob{}, false, nil
	}}
	backend := WithM1Reconciliation(base, func(context.Context) error { return errM1LocalCompositionOnly })
	job, found, err := backend.Claim(context.Background(), "worker", []workflow.JobRoute{
		{WorkflowType: "marketing_video", Kind: "compose"},
		{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryVideo},
		{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryCompose},
	}, time.Minute)
	if err != nil || !found || job.Kind != workflow.TaskWaitRecoveryCompose || !reflect.DeepEqual(tried, []string{"compose", workflow.TaskWaitRecoveryCompose}) {
		t.Fatal("accounting retry did not check only both local composition routes", tried, found, err)
	}
}

func TestWorkflowExecutionReadsOriginalAdmissionAndRejectsWrongProof(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 10*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	// The current editable draft is deliberately different from the request.
	f.save(t, "quoted-input", "后来编辑的私有草稿", "1")
	b := NewWorkflowExecutionBackend(f.transactions, f.creation)
	in, err := b.Load(ctx, j)
	if err != nil || in.Request.Prompt != "合成报价输入" || in.Command.ProjectID != f.project || in.Job != j {
		t.Fatal("worker lost the original accepted input", err)
	}
	for _, kind := range []string{"owner", "fence", "request", "task", "run", "workflow"} {
		bad := j
		switch kind {
		case "owner":
			bad.OwnerID = identity.NewID()
		case "fence":
			bad.Fence++
		case "request":
			bad.RequestID = identity.NewID()
		case "task":
			bad.VideoTaskID = identity.NewID()
		case "run":
			bad.RunID = identity.NewID()
		case "workflow":
			bad.WorkflowType = "other"
		}
		out, err := b.Load(ctx, bad)
		if err == nil || out.Request.Prompt != "" || out.Job.JobID != "" {
			t.Fatal("wrong execution identity exposed input", kind, err)
		}
	}
	if _, err := leases.Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	out, err := b.Load(ctx, j)
	if !errors.Is(err, workflow.ErrLeaseLost) || out.Request.Prompt != "" {
		t.Fatal("finished execution retained private input access", err)
	}
}

func TestWorkflowExecutionPublicationRollsBackAndReplaysOriginalResult(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 10*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	b := NewWorkflowExecutionBackend(f.transactions, f.creation)
	action := identity.NewID()
	want := errors.New("synthetic publication write failure")
	calls := 0
	result := WorkflowStageResult{Status: "failed", Publish: func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
		calls++
		if err := f.creation.RecordLocalFailureTx(ctx, creationstore.New(tx, creationstore.References{}), r.WorkspaceID, creation.LocalFailureInput{LocalFailureIdentity: creation.LocalFailureIdentity{TaskID: r.VideoTaskID, RequestID: r.RequestID, RunID: r.RunID, JobID: r.JobID, ResultID: r.ID, Fence: r.Fence, ReasonCode: "EXECUTION_PREPARATION_FAILED"}, OccurredAt: r.CreatedAt}); err != nil {
			return err
		}
		return want
	}}
	before := dagSnapshot(t, f)
	if err := b.Complete(ctx, j, action, result); !errors.Is(err, want) {
		t.Fatal("publication failure hidden", err)
	}
	if !reflect.DeepEqual(before, dagSnapshot(t, f)) {
		t.Fatal("failed publisher committed partial result or domain facts")
	}
	want = nil
	if err := b.Complete(ctx, j, action, result); err != nil {
		t.Fatal("original publication could not recover", err)
	}
	if err := b.Complete(ctx, j, action, result); err != nil {
		t.Fatal("original result replay was rejected", err)
	}
	if calls != 2 {
		t.Fatal("successful replay repeated domain publishing", calls)
	}
	var results, events int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM creation_task_events WHERE kind='local_execution_failed')`).Scan(&results, &events); err != nil {
		t.Fatal(err)
	}
	if results != 1 || events != 1 {
		t.Fatal("publication was not atomic or idempotent", results, events)
	}
}
