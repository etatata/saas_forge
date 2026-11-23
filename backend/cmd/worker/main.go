package main

import (
	"context"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/telemetry"
	"errors"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

type mailBatchProcessor interface {
	ProcessMailBatch(context.Context) (int, error)
}

func processMailBatch(ctx context.Context, processor mailBatchProcessor, logger telemetry.Logger) (int, error) {
	telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: "worker", Event: "mail.batch.started", Outcome: "ok"})
	count, err := processor.ProcessMailBatch(ctx)
	fields := map[string]string{"batch_count": strconv.Itoa(count)}
	if err != nil {
		kind := "delivery"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			kind = "cancelled"
		}
		fields["error_kind"] = kind
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: "mail.batch.failed", Outcome: "error", Fields: fields})
		return count, err
	}
	telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: "worker", Event: "mail.batch.completed", Outcome: "ok", Fields: fields})
	return count, nil
}

func run(ctx context.Context, logger telemetry.Logger) error {
	telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: "worker", Event: "process.started", Outcome: "ok"})
	runtime, closeIdentity, err := identityruntime.OpenFromEnvForRole(ctx, "worker")
	if err != nil {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "identity_bootstrap"}})
		return err
	}
	defer closeIdentity()
	var mail mailBatchProcessor
	if runtime != nil && runtime.Identity.HasMailSender() {
		mail = runtime.Identity
	}
	workflow, err := configuredM1Queue(runtime, logger)
	if err != nil {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "workflow_bootstrap"}})
		return err
	}
	notifications, err := configuredNotificationQueue(runtime, logger)
	if err != nil {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: "worker", Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "notification_bootstrap"}})
		return err
	}
	return runQueues(ctx, logger, mail, workflow, notifications, time.Minute)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	logger := telemetry.NewSlogLogger(os.Stderr)
	if err := run(ctx, logger); err != nil {
		os.Exit(1)
	}
}

var _ mailBatchProcessor = (*identity.Service)(nil)
