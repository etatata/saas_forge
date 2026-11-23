package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestM1WorkerDefersUnknownSubmissionThroughRegisteredControl(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	cfg.Controls = m1ControlPolicy()
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		posts++
		return nil, io.ErrUnexpectedEOF
	})}
	handlers, err := NewM1GenerationStages(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	ctx, cancel := context.WithCancel(context.Background())
	deferred := make(chan struct{})
	var once sync.Once
	worker := WorkflowWorker{
		Backend:  backend,
		Handlers: handlers,
		Config:   WorkflowWorkerConfig{PollInterval: time.Millisecond, LeaseTTL: time.Second, HeartbeatInterval: 50 * time.Millisecond, DatabaseTimeout: 200 * time.Millisecond, JobTimeout: 5 * time.Second, ShutdownTimeout: time.Second},
		Observe: func(event WorkflowWorkerEvent) {
			if event.Event == "workflow.job.deferred" {
				once.Do(func() { close(deferred) })
			}
		},
	}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	select {
	case <-deferred:
		cancel()
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("M1 worker did not persist control deferral")
	}
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var state string
	var attempts, permits, reservations, outputs, results int
	if err := f.db.QueryRow(`SELECT (SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_execution_control_events WHERE kind='admitted'),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM creation_stage_outputs),(SELECT count(*) FROM workflow_job_results)`).Scan(&state, &attempts, &permits, &reservations, &outputs, &results); err != nil {
		t.Fatal(err)
	}
	if state != "unknown" || attempts != 1 || permits != 1 || reservations != 1 || outputs != 0 || results != 0 || posts != 1 {
		t.Fatalf("worker bypassed or repeated control: state=%s attempts=%d permits=%d reservations=%d outputs=%d results=%d posts=%d", state, attempts, permits, reservations, outputs, results, posts)
	}
	var deferredCount int
	if err := f.db.QueryRow(`SELECT count(*) FROM workflow_job_deferrals`).Scan(&deferredCount); err != nil || deferredCount != 1 {
		t.Fatal("worker did not persist one deferral", deferredCount, err)
	}
}
