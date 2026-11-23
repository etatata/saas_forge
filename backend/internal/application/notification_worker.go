package application

import (
	"context"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
)

var ErrNotificationWorker = errors.New("notification worker unavailable or failed")
var ErrNotificationWorkerShutdown = errors.New("notification worker shutdown timeout")

type NotificationWorkerConfig struct{ PollInterval, DatabaseTimeout, ShutdownTimeout time.Duration }
type NotificationWorkerBackend interface {
	ProcessNext(context.Context) (bool, error)
}
type NotificationWorkerEvent struct{ Event, Outcome, ErrorKind string }
type NotificationWorker struct {
	Backend NotificationWorkerBackend
	Config  NotificationWorkerConfig
	Observe func(NotificationWorkerEvent)
}

func (c NotificationWorkerConfig) valid() bool {
	return c.PollInterval > 0 && c.PollInterval <= time.Minute && c.DatabaseTimeout > 0 && c.DatabaseTimeout <= time.Minute && c.ShutdownTimeout > 0 && c.ShutdownTimeout <= time.Minute
}
func (w *NotificationWorker) Validate() error {
	if w == nil || w.Backend == nil {
		return ErrNotificationWorker
	}
	if !w.Config.valid() {
		return kernel.ErrInvalid
	}
	return nil
}
func (w *NotificationWorker) emit(event, outcome, kind string) {
	if w.Observe != nil {
		w.Observe(NotificationWorkerEvent{Event: event, Outcome: outcome, ErrorKind: kind})
	}
}
func (w *NotificationWorker) Run(ctx context.Context) (result error) {
	if err := w.Validate(); err != nil {
		return err
	}
	runner := *w
	runner.emit("notifications.ready", "ok", "")
	defer func() {
		outcome, kind := "ok", ""
		if result != nil {
			outcome, kind = "error", "storage"
			if errors.Is(result, ErrNotificationWorkerShutdown) {
				kind = "shutdown_timeout"
			}
		}
		runner.emit("notifications.stopped", outcome, kind)
	}()
	for ctx.Err() == nil {
		processed, err := runner.step(ctx)
		if err != nil {
			if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return nil
			}
			kind := "storage"
			if errors.Is(err, ErrNotificationWorkerShutdown) {
				kind = "shutdown_timeout"
			}
			runner.emit("notifications.step.failed", "error", kind)
			return err
		}
		if processed {
			continue
		}
		timer := time.NewTimer(runner.Config.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

type notificationStepResult struct {
	processed bool
	err       error
}

func (w *NotificationWorker) step(parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, w.Config.DatabaseTimeout)
	defer cancel()
	done := make(chan notificationStepResult, 1)
	go func() {
		var out notificationStepResult
		defer func() {
			if recover() != nil {
				out = notificationStepResult{err: ErrNotificationWorker}
			}
			done <- out
		}()
		out.processed, out.err = w.Backend.ProcessNext(ctx)
	}()
	select {
	case out := <-done:
		if out.err != nil {
			return false, out.err
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return out.processed, nil
	case <-ctx.Done():
		cancel()
		timer := time.NewTimer(w.Config.ShutdownTimeout)
		defer timer.Stop()
		select {
		case out := <-done:
			if out.err != nil && !errors.Is(out.err, context.Canceled) && !errors.Is(out.err, context.DeadlineExceeded) {
				return false, out.err
			}
			return false, ctx.Err()
		case <-timer.C:
			return false, ErrNotificationWorkerShutdown
		}
	}
}

var _ NotificationWorkerBackend = (*TaskNotifications)(nil)
