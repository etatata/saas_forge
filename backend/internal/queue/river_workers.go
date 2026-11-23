package queue

import (
	"context"

	"github.com/riverqueue/river"
)

// RegisterDefaultWorkers defines the stable worker kinds used by the SaaSForge worker process.
// Business modules replace the handlers while keeping these kinds stable for queued jobs.
func RegisterDefaultWorkers() (*river.Workers, error) {
	workers := river.NewWorkers()
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(context.Context, *river.Job[AIJobArgs]) error { return nil })); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(context.Context, *river.Job[EmailJobArgs]) error { return nil })); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(context.Context, *river.Job[PaymentReconciliationJobArgs]) error { return nil })); err != nil {
		return nil, err
	}
	if err := river.AddWorkerSafely(workers, river.WorkFunc(func(context.Context, *river.Job[R2BackupJobArgs]) error { return nil })); err != nil {
		return nil, err
	}
	return workers, nil
}
