package application

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type notificationBackendFunc func(context.Context) (bool, error)

func (f notificationBackendFunc) ProcessNext(ctx context.Context) (bool, error) { return f(ctx) }
func notificationWorkerConfig() NotificationWorkerConfig {
	return NotificationWorkerConfig{PollInterval: time.Second, DatabaseTimeout: 100 * time.Millisecond, ShutdownTimeout: 100 * time.Millisecond}
}

func TestNotificationWorkerDrainsCommittedStepsThenCancelsIdleWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int64
	drained := make(chan struct{})
	worker := &NotificationWorker{Config: notificationWorkerConfig(), Backend: notificationBackendFunc(func(ctx context.Context) (bool, error) {
		if _, ok := ctx.Deadline(); !ok {
			return false, errors.New("database step has no deadline")
		}
		n := calls.Add(1)
		if n == 4 {
			close(drained)
			return false, nil
		}
		return n < 4, nil
	})}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	select {
	case <-drained:
	case err := <-done:
		t.Fatal("worker stopped before draining", err)
	case <-time.After(time.Second):
		t.Fatal("worker delayed each committed step instead of draining its bounded pass")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle poll did not cancel")
	}
	if calls.Load() != 4 {
		t.Fatal("worker started another step after cancellation", calls.Load())
	}
}

func TestNotificationWorkerDatabaseDeadlineAndPanicFailWithoutPayload(t *testing.T) {
	for _, kind := range []string{"deadline", "panic", "storage"} {
		t.Run(kind, func(t *testing.T) {
			var events []NotificationWorkerEvent
			private := errors.New("synthetic-private-notification-payload")
			worker := &NotificationWorker{Config: notificationWorkerConfig(), Observe: func(e NotificationWorkerEvent) { events = append(events, e) }, Backend: notificationBackendFunc(func(ctx context.Context) (bool, error) {
				switch kind {
				case "deadline":
					<-ctx.Done()
					return false, ctx.Err()
				case "panic":
					panic(private)
				default:
					return false, private
				}
			})}
			worker.Config.DatabaseTimeout = 10 * time.Millisecond
			err := worker.Run(context.Background())
			if err == nil {
				t.Fatal("failed step returned success")
			}
			if kind == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if kind == "panic" && !errors.Is(err, ErrNotificationWorker) {
				t.Fatal("panic escaped safe classification", err)
			}
			if kind == "storage" && !errors.Is(err, private) {
				t.Fatal("storage failure was hidden", err)
			}
			failed := false
			for _, e := range events {
				if strings.Contains(e.Event+e.Outcome+e.ErrorKind, "private") {
					t.Fatal("private backend error leaked", e)
				}
				if e.Event == "notifications.step.failed" && e.Outcome == "error" {
					failed = true
				}
			}
			if !failed {
				t.Fatal("queue stopped without an observable failure", events)
			}
		})
	}
}

func TestNotificationWorkerStopsWithinBoundWhenBackendIgnoresCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	worker := &NotificationWorker{Config: notificationWorkerConfig(), Backend: notificationBackendFunc(func(context.Context) (bool, error) { close(entered); <-release; return true, nil })}
	worker.Config.ShutdownTimeout = 20 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("backend did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotificationWorkerShutdown) {
			t.Fatal("ignored cancellation claimed clean shutdown", err)
		}
	case <-time.After(time.Second):
		t.Fatal("notification shutdown was unbounded")
	}
}

func TestNotificationWorkerCancellationPreservesGenuineFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	want := errors.New("synthetic final storage failure")
	worker := &NotificationWorker{Config: notificationWorkerConfig(), Backend: notificationBackendFunc(func(ctx context.Context) (bool, error) { close(entered); <-ctx.Done(); return false, want })}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("backend did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, want) {
			t.Fatal("cancellation hid failure", err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
}

func TestNotificationWorkerRequiresExplicitFiniteProcessConfiguration(t *testing.T) {
	worker := &NotificationWorker{Backend: notificationBackendFunc(func(context.Context) (bool, error) {
		t.Fatal("invalid configuration invoked storage")
		return false, nil
	})}
	if err := worker.Validate(); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("missing configuration gained defaults", err)
	}
	worker.Config = notificationWorkerConfig()
	worker.Config.DatabaseTimeout = 24 * time.Hour
	if err := worker.Validate(); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unbounded database budget accepted", err)
	}
}
