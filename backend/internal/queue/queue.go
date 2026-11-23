package queue

import (
	"errors"
	"sync"
)

type FailureKind string

const (
	Retryable FailureKind = "retryable"
	Permanent FailureKind = "permanent"
)

type Job struct {
	ID, Kind, IdempotencyKey string
	Attempts                 int
	Failure                  FailureKind
}

type Queue struct {
	mu   sync.Mutex
	jobs []Job
	seen map[string]struct{}
}

func New() *Queue { return &Queue{seen: map[string]struct{}{}} }

func (q *Queue) Enqueue(job Job) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if job.IdempotencyKey == "" {
		return errors.New("idempotency key is required")
	}
	if _, ok := q.seen[job.IdempotencyKey]; ok {
		return nil
	}
	q.seen[job.IdempotencyKey] = struct{}{}
	q.jobs = append(q.jobs, job)
	return nil
}

func (q *Queue) Next() (Job, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		return Job{}, false
	}
	job := q.jobs[0]
	q.jobs = q.jobs[1:]
	return job, true
}

func (q *Queue) Requeue(job Job) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if job.Failure != Retryable || job.Attempts >= 3 {
		return false
	}
	job.Attempts++
	job.IdempotencyKey += "#retry"
	q.jobs = append(q.jobs, job)
	return true
}
