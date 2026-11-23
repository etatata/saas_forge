package application

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type workerMemory struct {
	mu        sync.Mutex
	job       workflow.LeasedJob
	claimed   bool
	beats     int
	completed int
	beat      chan struct{}
	cancel    context.CancelFunc
	beatErr   error
}

func (m *workerMemory) Claim(_ context.Context, owner string, routes []workflow.JobRoute, _ time.Duration) (workflow.LeasedJob, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.claimed {
		return workflow.LeasedJob{}, false, nil
	}
	if len(routes) != 1 || routes[0] != (workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}) {
		return workflow.LeasedJob{}, false, kernel.ErrInvalid
	}
	m.claimed = true
	m.job.OwnerID = owner
	return m.job, true, nil
}
func (m *workerMemory) Heartbeat(context.Context, workflow.JobProof, time.Duration) (workflow.LeasedJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.beats++
	select {
	case m.beat <- struct{}{}:
	default:
	}
	return m.job, m.beatErr
}

func TestWorkflowWorkerRejectsInvalidRegistrationAndUnboundedControl(t *testing.T) {
	for _, kind := range []string{"no_backend", "no_handler", "duplicate", "nil_executor", "invalid_pair", "zero_timeout", "heartbeat_overflow"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			m := &workerMemory{cancel: cancel}
			h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) {
				return WorkflowStageResult{}, nil
			}}
			w := WorkflowWorker{Backend: m, Handlers: []WorkflowStageHandler{h}, Config: workerTestConfig()}
			switch kind {
			case "no_backend":
				w.Backend = nil
			case "no_handler":
				w.Handlers = nil
			case "duplicate":
				w.Handlers = append(w.Handlers, h)
			case "nil_executor":
				w.Handlers[0].Execute = nil
			case "invalid_pair":
				w.Handlers[0].Route.Kind = "bad kind"
			case "zero_timeout":
				w.Config.JobTimeout = 0
			case "heartbeat_overflow":
				w.Config.HeartbeatInterval = time.Duration(math.MaxInt64)
			}
			if err := w.Run(ctx); err == nil {
				t.Fatal("unsafe worker configuration accepted")
			}
			if m.claimed {
				t.Fatal("invalid configuration claimed a job")
			}
		})
	}
}

func TestWorkflowWorkerBoundsShutdownAndNeverPublishesIgnoredCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	m := &workerMemory{job: workflow.LeasedJob{WorkflowType: "marketing_video", Kind: "stage_start"}, beat: make(chan struct{}, 1), cancel: cancel}
	h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) {
		close(entered)
		<-release
		defer close(finished)
		return WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}, nil
	}}
	w := WorkflowWorker{Backend: m, Handlers: []WorkflowStageHandler{h}, Config: workerTestConfig()}
	sink := &workerEventMemory{}
	w.Observe = sink.Record
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrWorkerShutdown) {
			t.Fatal("shutdown falsely reported drained execution", err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker shutdown was unbounded")
	}
	unblock()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("fixture did not finish after being released")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.completed != 0 {
		t.Fatal("canceled executor published a result")
	}
	found := false
	for _, event := range sink.Events() {
		if event.Event == "workflow.stopped" && event.Outcome == "error" && event.ErrorKind == "shutdown_timeout" {
			found = true
		}
	}
	if !found {
		t.Fatal("undrained workflow was reported as normal stop")
	}
}

func TestWorkflowWorkerLeaseLossCancelsHandlerWithoutPublishingOrRetrying(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m := &workerMemory{job: workflow.LeasedJob{WorkflowType: "marketing_video", Kind: "stage_start"}, beat: make(chan struct{}, 1), cancel: cancel, beatErr: workflow.ErrLeaseLost}
	h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(ctx context.Context, _ WorkflowStageInput) (WorkflowStageResult, error) {
		<-ctx.Done()
		return WorkflowStageResult{}, ctx.Err()
	}}
	w := WorkflowWorker{Backend: m, Handlers: []WorkflowStageHandler{h}, Config: workerTestConfig()}
	if err := w.Run(ctx); !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("lease loss was hidden", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.completed != 0 || m.beats != 1 {
		t.Fatal("lost lease was published or retried", m.completed, m.beats)
	}
}

func TestWorkflowWorkerRejectsInvalidPublicationAndRedactsHandlerPanic(t *testing.T) {
	for _, kind := range []string{"nil_publisher", "invalid_status", "panic"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			m := &workerMemory{job: workflow.LeasedJob{WorkflowType: "marketing_video", Kind: "stage_start"}, beat: make(chan struct{}, 1), cancel: cancel}
			sink := &workerEventMemory{}
			h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(context.Context, WorkflowStageInput) (WorkflowStageResult, error) {
				if kind == "panic" {
					panic("private input and token must not enter lifecycle")
				}
				out := WorkflowStageResult{Status: "succeeded"}
				if kind == "invalid_status" {
					out.Status = "unknown"
					out.Publish = func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }
				}
				return out, nil
			}}
			w := WorkflowWorker{Backend: m, Handlers: []WorkflowStageHandler{h}, Config: workerTestConfig(), Observe: sink.Record}
			err := w.Run(ctx)
			if kind == "panic" {
				if !errors.Is(err, ErrStageExecution) {
					t.Fatal("panic escaped safe classification", err)
				}
			} else if !errors.Is(err, kernel.ErrInvalid) {
				t.Fatal("invalid stage result accepted", err)
			}
			if m.completed != 0 {
				t.Fatal("invalid stage published")
			}
			for _, e := range sink.Events() {
				if e.ErrorKind != "" && e.ErrorKind != "execution" && e.ErrorKind != "lease_lost" {
					t.Fatal("unsafe handler payload in lifecycle", e)
				}
			}
		})
	}
}

type workerEventMemory struct {
	mu     sync.Mutex
	events []WorkflowWorkerEvent
}

func (m *workerEventMemory) Record(e WorkflowWorkerEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
}
func (m *workerEventMemory) Events() []WorkflowWorkerEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]WorkflowWorkerEvent(nil), m.events...)
}
func (m *workerMemory) Load(_ context.Context, j workflow.LeasedJob) (WorkflowStageInput, error) {
	return WorkflowStageInput{Job: j}, nil
}
func (m *workerMemory) Complete(_ context.Context, _ workflow.LeasedJob, _ string, r WorkflowStageResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Status != "succeeded" || r.Publish == nil {
		return kernel.ErrInvalid
	}
	m.completed++
	m.cancel()
	return nil
}
func workerTestConfig() WorkflowWorkerConfig {
	return WorkflowWorkerConfig{PollInterval: 5 * time.Millisecond, LeaseTTL: time.Second, HeartbeatInterval: 10 * time.Millisecond, DatabaseTimeout: 100 * time.Millisecond, JobTimeout: 3 * time.Second, ShutdownTimeout: 100 * time.Millisecond}
}

func TestWorkflowWorkerDispatchesRegisteredPairAndHeartbeatsBeforePublishing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	m := &workerMemory{job: workflow.LeasedJob{WorkspaceID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), WorkflowType: "marketing_video", Kind: "stage_start", Fence: 1}, beat: make(chan struct{}, 2), cancel: cancel}
	h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
		if in.Job.JobID != m.job.JobID {
			t.Error("executor received another job")
		}
		for i := 0; i < 2; i++ {
			select {
			case <-m.beat:
			case <-ctx.Done():
				return WorkflowStageResult{}, ctx.Err()
			}
		}
		return WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}, nil
	}}
	w := WorkflowWorker{Backend: m, Handlers: []WorkflowStageHandler{h}, Config: workerTestConfig()}
	if err := w.Run(ctx); err != nil {
		t.Fatal("registered worker did not execute", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.completed != 1 || m.beats < 2 {
		t.Fatal("missing dispatch, heartbeats or completion", m.completed, m.beats)
	}
}
