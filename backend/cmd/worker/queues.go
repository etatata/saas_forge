package main

import (
	"context"
	"errors"
	"time"

	"dianying.local/backend/internal/telemetry"
)

type workflowQueue interface{ Run(context.Context) error }
type notificationQueue interface{ Run(context.Context) error }

var errQueueShutdown = errors.New("worker queues shutdown timeout")
var errQueueStopped = errors.New("worker queue stopped unexpectedly")

func runQueues(ctx context.Context, logger telemetry.Logger, mail mailBatchProcessor, workflow workflowQueue, notifications notificationQueue, shutdown time.Duration) (result error) {
	if shutdown <= 0 || shutdown > time.Minute {
		return errQueueShutdown
	}
	emit := func(event, outcome string) {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: event, Outcome: outcome})
	}
	defer func() {
		outcome := "ok"
		if result != nil {
			outcome = "error"
			emit("process.failed", outcome)
		}
		emit("process.stopped", outcome)
	}()
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 3)
	remaining := 0
	start := func(fn func(context.Context) error) {
		remaining++
		go func() {
			var err error
			defer func() {
				if recover() != nil {
					err = errQueueStopped
				}
				done <- err
			}()
			err = fn(child)
		}()
	}
	if mail == nil {
		emit("mail.unconfigured", "ok")
	} else {
		emit("mail.ready", "ok")
		start(func(ctx context.Context) error { return runMailQueue(ctx, mail, logger) })
	}
	if workflow == nil {
		emit("workflow.unconfigured", "ok")
	} else {
		start(workflow.Run)
	}
	if notifications == nil {
		emit("notifications.unconfigured", "ok")
	} else {
		start(notifications.Run)
	}
	if remaining == 0 {
		emit("process.bootstrap_unconfigured", "ok")
		<-ctx.Done()
		return nil
	}
	emit("process.ready", "ok")
	select {
	case <-ctx.Done():
	case err := <-done:
		remaining--
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			result = err
		} else if ctx.Err() == nil {
			result = err
			if result == nil {
				result = errQueueStopped
			}
		}
	}
	cancel()
	timer := time.NewTimer(shutdown)
	defer timer.Stop()
	for remaining > 0 {
		select {
		case err := <-done:
			remaining--
			if result == nil && err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				result = err
			}
		case <-timer.C:
			return errQueueShutdown
		}
	}
	return result
}

func runMailQueue(ctx context.Context, processor mailBatchProcessor, logger telemetry.Logger) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		batch, cancel := context.WithTimeout(ctx, 25*time.Second)
		_, _ = processMailBatch(batch, processor, logger)
		cancel()
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return nil
}
