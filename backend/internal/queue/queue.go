package queue

import (
	"errors"
	"sync"
	"time"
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

type Lease struct {
	JobID     string
	ExpiresAt time.Time
}

type Queue struct {
	mu     sync.Mutex
	jobs   []Job
	seen   map[string]struct{}
	leases map[string]Lease
}

func New() *Queue { return &Queue{seen: map[string]struct{}{}, leases: map[string]Lease{}} }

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

func (q *Queue) Lease(job Job, now time.Time, lifetime time.Duration) Lease {
	q.mu.Lock()
	defer q.mu.Unlock()
	lease := Lease{JobID: job.ID, ExpiresAt: now.Add(lifetime)}
	q.leases[job.ID] = lease
	return lease
}

func (q *Queue) Renew(jobID string, now time.Time, lifetime time.Duration) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	lease, ok := q.leases[jobID]
	if !ok || now.After(lease.ExpiresAt) {
		return false
	}
	lease.ExpiresAt = now.Add(lifetime)
	q.leases[jobID] = lease
	return true
}

func (q *Queue) LeaseExpired(jobID string, now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	lease, ok := q.leases[jobID]
	return ok && !now.Before(lease.ExpiresAt)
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
