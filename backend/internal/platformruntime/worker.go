package platformruntime

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"saasforge.local/backend/internal/queue"
)

func RunWorker(ctx context.Context, runtime *Runtime, logger *slog.Logger, overrides ...queue.WorkerHandlers) error {
	if logger == nil {
		logger = slog.Default()
	}
	if runtime == nil || runtime.DB == nil {
		return fmt.Errorf("worker runtime database is unavailable")
	}
	handlers := runtime.WorkerHandlers
	if len(overrides) > 0 {
		handlers = overrides[0]
	}
	workers, err := queue.RegisterDefaultWorkers(handlers)
	if err != nil {
		return err
	}
	client, err := river.NewClient(riverpgxv5.New(runtime.DB), &river.Config{
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{river.NewPeriodicJob(river.PeriodicInterval(5*time.Second), func() (river.JobArgs, *river.InsertOpts) {
			return queue.FileVerificationArgs{}, &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: 5 * time.Second}}
		}, &river.PeriodicJobOpts{RunOnStart: true})},
		SoftStopTimeout: 10 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("create river client: %w", err)
	}
	if err := client.Start(ctx); err != nil {
		return fmt.Errorf("start river client: %w", err)
	}
	logger.InfoContext(ctx, "worker ready", "queues", []string{"ai", "email", "payment", "subscription", "r2"})
	if runtime.Modules.AdminAuth != nil && runtime.Modules.Mail != nil {
		mailCtx, stopMail := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			deliverAdminMail(mailCtx, runtime, logger)
		}()
		defer func() {
			stopMail()
			<-done
		}()
	}
	<-client.Stopped()
	logger.Info("worker stopped")
	return nil
}

func deliverAdminMail(ctx context.Context, runtime *Runtime, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if _, err := runtime.Modules.AdminAuth.ProcessMailBatch(ctx); err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "admin mail delivery needs retry")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
