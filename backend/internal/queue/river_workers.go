package queue

import (
	"context"
	"errors"

	"github.com/riverqueue/river"
)

var ErrHandlerUnavailable = errors.New("river worker handler is unavailable")

type WorkerHandlers struct {
	Files        func(context.Context) error
	AI           func(context.Context, AIJobArgs) error
	Email        func(context.Context, EmailJobArgs) error
	Payment      func(context.Context, PaymentReconciliationJobArgs) error
	Subscription func(context.Context, SubscriptionReconciliationJobArgs) error
	R2           func(context.Context, R2BackupJobArgs) error
}

func RegisterDefaultWorkers(handlers WorkerHandlers) (*river.Workers, error) {
	workers := river.NewWorkers()
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[AIJobArgs]) error {
		if handlers.AI == nil {
			return ErrHandlerUnavailable
		}
		return handlers.AI(ctx, job.Args)
	})); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[EmailJobArgs]) error {
		if handlers.Email == nil {
			return ErrHandlerUnavailable
		}
		return handlers.Email(ctx, job.Args)
	})); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[PaymentReconciliationJobArgs]) error {
		if handlers.Payment == nil {
			return ErrHandlerUnavailable
		}
		return handlers.Payment(ctx, job.Args)
	})); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[SubscriptionReconciliationJobArgs]) error {
		if handlers.Subscription == nil {
			return ErrHandlerUnavailable
		}
		return handlers.Subscription(ctx, job.Args)
	})); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[R2BackupJobArgs]) error {
		if handlers.R2 == nil {
			return ErrHandlerUnavailable
		}
		return handlers.R2(ctx, job.Args)
	})); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(ctx context.Context, _ *river.Job[FileVerificationArgs]) error {
		if handlers.Files == nil {
			return ErrHandlerUnavailable
		}
		return handlers.Files(ctx)
	})); err != nil {
		return nil, err
	}
	return workers, nil
}
