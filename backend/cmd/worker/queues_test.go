package main

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/telemetry"
)

type queueFunc func(context.Context) error

func (f queueFunc) Run(ctx context.Context) error { return f(ctx) }

type mailFunc func(context.Context) (int, error)

func (f mailFunc) ProcessMailBatch(ctx context.Context) (int, error) { return f(ctx) }

func TestWorkerQueuesRunEachConfiguredQueueIndependently(t *testing.T) {
	for _, kind := range []string{"workflow_only", "mail_only"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			entered := make(chan struct{})
			var mail mailBatchProcessor
			var queue workflowQueue
			if kind == "workflow_only" {
				queue = queueFunc(func(ctx context.Context) error { close(entered); <-ctx.Done(); return nil })
			} else {
				var once sync.Once
				mail = mailFunc(func(ctx context.Context) (int, error) { once.Do(func() { close(entered) }); return 0, nil })
			}
			sink := telemetry.NewRecordSink(20)
			done := make(chan error, 1)
			go func() { done <- runQueues(ctx, telemetry.NewSinkLogger(sink), mail, queue, nil, 100*time.Millisecond) }()
			select {
			case <-entered:
			case err := <-done:
				t.Fatal("configured queue did not run", err)
			case <-time.After(time.Second):
				t.Fatal("queue start timeout")
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("queue did not stop")
			}
			missing := "workflow.unconfigured"
			if kind == "workflow_only" {
				missing = "mail.unconfigured"
			}
			found := false
			for _, e := range sink.Events() {
				if e.Event == missing {
					found = true
				}
			}
			if !found {
				t.Fatal("missing queue was not reported separately", missing)
			}
		})
	}
}

func TestWorkerQueueFailureCancelsPeerAndPreservesSafeError(t *testing.T) {
	entered, stopped := make(chan struct{}), make(chan struct{})
	want := errors.New("synthetic private failure")
	mail := mailFunc(func(ctx context.Context) (int, error) {
		close(entered)
		<-ctx.Done()
		close(stopped)
		return 0, ctx.Err()
	})
	queue := queueFunc(func(context.Context) error { <-entered; return want })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := runQueues(ctx, nil, mail, queue, nil, 100*time.Millisecond); !errors.Is(err, want) {
		t.Fatal("queue failure hidden", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("peer queue was left running")
	}
}

func TestWorkerQueueShutdownHasFiniteProcessBound(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	queue := queueFunc(func(context.Context) error { close(entered); <-release; return nil })
	done := make(chan error, 1)
	go func() { done <- runQueues(ctx, nil, nil, queue, nil, 20*time.Millisecond) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal("queue did not start", err)
	case <-time.After(time.Second):
		t.Fatal("queue start timeout")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, errQueueShutdown) {
			t.Fatal("shutdown claimed to have drained", err)
		}
	case <-time.After(time.Second):
		t.Fatal("unbounded shutdown")
	}
}

func TestWorkerQueueDrainPreservesShutdownFailureAfterSignal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	want := errors.New("synthetic worker failed to drain")
	queue := queueFunc(func(ctx context.Context) error { close(entered); <-ctx.Done(); return want })
	sink := telemetry.NewRecordSink(10)
	done := make(chan error, 1)
	go func() { done <- runQueues(ctx, telemetry.NewSinkLogger(sink), nil, queue, nil, 100*time.Millisecond) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("queue did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, want) {
			t.Fatal("signal hid an undrained worker", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queue did not stop")
	}
	found := false
	for _, e := range sink.Events() {
		if e.Event == "process.stopped" && e.Outcome == "error" {
			found = true
		}
	}
	if !found {
		t.Fatal("failed drain was reported as normal process stop")
	}
}

type queueReadyLogger struct{ ready func() }

func (l queueReadyLogger) Log(context.Context, telemetry.RequestLog) {}
func (l queueReadyLogger) LogLifecycle(_ context.Context, e telemetry.LifecycleEvent) {
	if e.Event == "process.ready" {
		l.ready()
	}
}

func TestWorkerQueueKeepsErrorWhenCancellationAndExitAreBothReady(t *testing.T) {
	for attempt := 0; attempt < 64; attempt++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		returned := make(chan struct{})
		want := errors.New("synthetic simultaneous shutdown failure")
		queue := queueFunc(func(context.Context) error { close(returned); return want })
		logger := queueReadyLogger{ready: func() { <-returned; runtime.Gosched() }}
		if err := runQueues(ctx, logger, nil, queue, nil, 100*time.Millisecond); !errors.Is(err, want) {
			t.Fatal("simultaneous cancellation discarded queue error", attempt, err)
		}
	}
}
