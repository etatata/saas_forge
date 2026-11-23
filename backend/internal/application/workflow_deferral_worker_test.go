package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type deferringWorkerMemory struct {
	*workerMemory
	deferred int
	until    time.Time
}

func (m *deferringWorkerMemory) Defer(_ context.Context, j workflow.LeasedJob, _ string, in WorkflowStageDeferral) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j.JobID != m.job.JobID {
		return kernel.ErrConflict
	}
	m.deferred++
	m.until = in.Until
	return nil
}

func TestWorkflowWorkerDefersWithoutReportingTechnicalCompletion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m := &deferringWorkerMemory{workerMemory: &workerMemory{job: workflow.LeasedJob{WorkspaceID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), VideoTaskID: kernel.NewID(), RequestID: kernel.NewID(), WorkflowType: "marketing_video", Kind: "stage_start", Fence: 1}, beat: make(chan struct{}, 1), cancel: cancel}}
	until := time.Now().Add(time.Minute)
	events := []string{}
	w := WorkflowWorker{Backend: m, Config: workerTestConfig(), Handlers: []WorkflowStageHandler{{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) {
		return WorkflowStageResult{Deferral: &WorkflowStageDeferral{Until: until, Reason: "external_wait"}}, nil
	}}}, Observe: func(e WorkflowWorkerEvent) {
		events = append(events, e.Event)
		if e.Event == "workflow.job.deferred" {
			cancel()
		}
	}}
	if e := w.Run(ctx); e != nil {
		t.Fatal("valid wait stopped worker", e)
	}
	if m.deferred != 1 || !m.until.Equal(until) || m.completed != 0 {
		t.Fatal("wait became result or was dropped", m.deferred, m.completed)
	}
	for _, e := range events {
		if e == "workflow.job.completed" || e == "workflow.job.failed" {
			t.Fatal("wait was reported as terminal", events)
		}
	}
}

func TestWorkflowWorkerRejectsMixedAndUnconfiguredDeferral(t *testing.T) {
	for _, kind := range []string{"mixed_status", "mixed_publish", "mixed_authorization", "zero_time", "private_reason", "unsupported_backend"} {
		t.Run(kind, func(t *testing.T) {
			m := &deferringWorkerMemory{workerMemory: &workerMemory{job: workflow.LeasedJob{WorkflowType: "marketing_video", Kind: "stage_start"}, beat: make(chan struct{}, 1)}}
			var backend WorkflowExecutionBackend = m
			if kind == "unsupported_backend" {
				backend = m.workerMemory
			}
			r := WorkflowStageResult{Deferral: &WorkflowStageDeferral{Until: time.Now().Add(time.Minute), Reason: "account_wait"}}
			switch kind {
			case "mixed_status":
				r.Status = "succeeded"
			case "mixed_publish":
				r.Publish = func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }
			case "mixed_authorization":
				r.AuthorizePublish = func(context.Context, *sql.Tx) error { return nil }
			case "zero_time":
				r.Deferral.Until = time.Time{}
			case "private_reason":
				r.Deferral.Reason = "SYNTHETIC_PRIVATE_PROVIDER_ERROR"
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			w := WorkflowWorker{Backend: backend, Config: workerTestConfig(), Handlers: []WorkflowStageHandler{{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) { return r, nil }}}}
			e := w.Run(ctx)
			want := kernel.ErrInvalid
			if kind == "unsupported_backend" {
				want = ErrWorkerUnavailable
			}
			if !errors.Is(e, want) || m.completed != 0 || m.deferred != 0 {
				t.Fatal("invalid wait reached a mutation", kind, e)
			}
		})
	}
}

func TestWorkflowWorkerRealWaitReleasesLeaseAndResumesOriginalInput(t *testing.T) {
	f, _, _, _ := confirmationFixture(t)
	if e := f.service.billing.Grant(context.Background(), f.session, f.wid, "deferred-worker-grant", 100); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(context.Background(), f.session, f.wid, f.project, "bound-quote", "deferred-worker-confirm"); e != nil {
		t.Fatal(e)
	}
	f.save(t, "quoted-input", "later private draft remains separate", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deferred := make(chan struct{}, 1)
	resumed := make(chan WorkflowStageInput, 1)
	calls := 0
	w := WorkflowWorker{Backend: NewWorkflowExecutionBackend(f.transactions, f.creation), Config: WorkflowWorkerConfig{PollInterval: 5 * time.Millisecond, LeaseTTL: time.Second, HeartbeatInterval: 50 * time.Millisecond, DatabaseTimeout: 200 * time.Millisecond, JobTimeout: 2 * time.Second, ShutdownTimeout: 200 * time.Millisecond}, Observe: func(e WorkflowWorkerEvent) {
		if e.Event == "workflow.job.deferred" {
			deferred <- struct{}{}
		}
	}, Handlers: []WorkflowStageHandler{{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
		calls++
		if calls == 1 {
			return WorkflowStageResult{Deferral: &WorkflowStageDeferral{Until: time.Now().Add(500 * time.Millisecond), Reason: "external_wait"}}, nil
		}
		resumed <- in
		<-ctx.Done()
		return WorkflowStageResult{}, ctx.Err()
	}}}}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-deferred:
	case e := <-done:
		t.Fatal("worker stopped before wait", e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var queued bool
	var results, attempts int
	if e := f.db.QueryRow(`SELECT status='queued' AND lease_owner IS NULL AND lease_until IS NULL AND next_run_at>clock_timestamp(),(SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM ai_attempts) FROM workflow_jobs`).Scan(&queued, &results, &attempts); e != nil || !queued || results != 0 || attempts != 0 {
		t.Fatal("waiting worker retained lease or emitted completion", queued, results, attempts, e)
	}
	select {
	case in := <-resumed:
		if in.Request.Prompt != "合成报价输入" || in.Job.Fence != 2 {
			t.Fatal("resumed changed frozen source or fence", in.Job.Fence)
		}
	case e := <-done:
		t.Fatal("worker stopped while waiting", e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("worker failed to drain")
	}
}

type conditionalDeferringMemory struct{ *deferringWorkerMemory }

func (m *conditionalDeferringMemory) CompleteOrDefer(ctx context.Context, j workflow.LeasedJob, action string, _ WorkflowStageResult) (*WorkflowStageDeferral, error) {
	wait := &WorkflowStageDeferral{Until: time.Now().Add(time.Minute), Reason: "reconciling"}
	if e := m.Defer(ctx, j, action, *wait); e != nil {
		return nil, e
	}
	return wait, nil
}
func TestWorkflowWorkerReportsCommittedPublicationDeferralWithoutCompletion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m := &conditionalDeferringMemory{&deferringWorkerMemory{workerMemory: &workerMemory{job: workflow.LeasedJob{WorkspaceID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), VideoTaskID: kernel.NewID(), RequestID: kernel.NewID(), WorkflowType: "marketing_video", Kind: "stage_start", Fence: 1}, beat: make(chan struct{}, 1), cancel: cancel}}}
	events := []string{}
	w := WorkflowWorker{Backend: m, Config: workerTestConfig(), Handlers: []WorkflowStageHandler{{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) {
		return WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}, nil
	}}}, Observe: func(e WorkflowWorkerEvent) {
		events = append(events, e.Event)
		if e.Event == "workflow.job.deferred" {
			cancel()
		}
	}}
	if e := w.Run(ctx); e != nil {
		t.Fatal(e)
	}
	if m.deferred != 1 || m.completed != 0 {
		t.Fatal("publication-side wait was lost", m.deferred, m.completed, events)
	}
	for _, event := range events {
		if event == "workflow.job.completed" {
			t.Fatal("deferred job reported completed", events)
		}
	}
}
