package workflow

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type leaseMemory struct {
	LeaseStore
	fact                     LeaseFact
	now                      time.Time
	afterLock                func()
	result                   *JobResult
	writes, events, finished int
}

func (m *leaseMemory) LockNextJob(context.Context, []JobRoute) (LeaseFact, bool, error) {
	if m.afterLock != nil {
		m.afterLock()
	}
	return m.fact, true, nil
}
func (m *leaseMemory) LockJob(context.Context, string, string) (LeaseFact, error) {
	if m.afterLock != nil {
		m.afterLock()
	}
	return m.fact, nil
}
func (m *leaseMemory) DBNow(context.Context) (time.Time, error) { return m.now, nil }
func (m *leaseMemory) AcquireJob(_ context.Context, _ int64, j LeasedJob) error {
	m.writes++
	m.fact.Job = j
	m.fact.Status = "running"
	return nil
}
func (m *leaseMemory) RenewJob(_ context.Context, j LeasedJob) error {
	m.writes++
	m.fact.Job = j
	return nil
}
func (m *leaseMemory) FindJobResult(context.Context, string, string) (JobResult, bool, error) {
	if m.result == nil {
		return JobResult{}, false, nil
	}
	return *m.result, true, nil
}
func (m *leaseMemory) InsertJobResult(_ context.Context, r JobResult) error {
	m.writes++
	m.result = &r
	return nil
}
func (m *leaseMemory) AppendJobResult(context.Context, JobResult, time.Time) error {
	m.events++
	return nil
}
func (m *leaseMemory) FinishJob(context.Context, JobProof, string) error { m.finished++; return nil }
func memoryLease() *leaseMemory {
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	return &leaseMemory{now: now, fact: LeaseFact{Job: LeasedJob{WorkspaceID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), VideoTaskID: kernel.NewID(), RequestID: kernel.NewID(), WorkflowType: "marketing_video", Kind: "stage_start", OwnerID: kernel.NewID(), Fence: 1, LeaseUntil: now.Add(time.Minute)}, Status: "running", RunStatus: "queued", JobSchema: 1, RunSchema: 1, NextRunAt: now}}
}
func TestJobLeaseClockIsReadAfterLockAndAfterPublication(t *testing.T) {
	m := memoryLease()
	p := m.fact.Job.Proof()
	m.afterLock = func() { m.now = m.fact.Job.LeaseUntil }
	if _, err := HeartbeatJobTx(context.Background(), m, p, time.Second); !errors.Is(err, ErrLeaseLost) || m.writes != 0 {
		t.Fatal("lock wait revived expired lease", err, m.writes)
	}
	m = memoryLease()
	p = m.fact.Job.Proof()
	_, err := CompleteJobTx(context.Background(), m, p, JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, func(context.Context, JobResult) error { m.now = m.fact.Job.LeaseUntil; return nil })
	if !errors.Is(err, ErrLeaseLost) || m.events != 0 || m.finished != 0 {
		t.Fatal("expired publication advanced job", err, m.events, m.finished)
	}
}
func TestJobLeaseClaimKeepsRegisteredPairsAndFenceBoundaries(t *testing.T) {
	for _, scenario := range []string{"pair", "future_schema", "max_fence", "future_queue"} {
		t.Run(scenario, func(t *testing.T) {
			m := memoryLease()
			m.fact.Status = "queued"
			routes := []JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
			switch scenario {
			case "pair":
				routes = []JobRoute{{WorkflowType: "marketing_video", Kind: "other"}, {WorkflowType: "other", Kind: "stage_start"}}
			case "future_schema":
				m.fact.JobSchema = 2
			case "max_fence":
				m.fact.Job.Fence = math.MaxInt64
			case "future_queue":
				m.fact.NextRunAt = m.now.Add(time.Minute)
			}
			if _, found, err := ClaimJobTx(context.Background(), m, kernel.NewID(), routes, time.Second); !errors.Is(err, kernel.ErrConflict) || found || m.writes != 0 {
				t.Fatal("invalid claim wrote lease", found, err, m.writes)
			}
		})
	}
}
func TestJobLeaseHeartbeatDoesNotShortenLeaseAndCommitFailureReturnsNoProof(t *testing.T) {
	m := memoryLease()
	before := m.fact.Job.LeaseUntil
	if out, err := HeartbeatJobTx(context.Background(), m, m.fact.Job.Proof(), time.Second); err != nil || !out.LeaseUntil.Equal(before) {
		t.Fatal("heartbeat shortened lease", out, err)
	}
	m = memoryLease()
	m.fact.Status = "queued"
	m.fact.Job.Fence = 0
	want := errors.New("synthetic lease commit failure")
	svc := NewLeases(func(ctx context.Context, fn func(LeaseStore) error) error {
		if err := fn(m); err != nil {
			return err
		}
		return want
	})
	if out, found, err := svc.Claim(context.Background(), kernel.NewID(), []JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Second); !errors.Is(err, want) || found || out.JobID != "" {
		t.Fatal("uncommitted proof escaped", out, found, err)
	}
}

func TestJobLeaseCompletedReceiptSurvivesExpiryWithoutRepublishing(t *testing.T) {
	m := memoryLease()
	p := m.fact.Job.Proof()
	r := JobResult{ID: kernel.NewID(), WorkspaceID: p.WorkspaceID, JobID: p.JobID, OwnerID: p.OwnerID, Fence: p.Fence, Status: "succeeded", CreatedAt: m.now, LeaseUntil: m.fact.Job.LeaseUntil}
	m.result = &r
	m.now = m.fact.Job.LeaseUntil.Add(time.Hour)
	m.fact.Status = "succeeded"
	m.fact.Job.OwnerID = ""
	m.fact.Job.LeaseUntil = time.Time{}
	m.fact.RunStatus = "succeeded"
	out, err := CompleteJobTx(context.Background(), m, p, JobCompletion{ID: r.ID, Status: r.Status}, func(context.Context, JobResult) error {
		t.Fatal("receipt replay republished business output")
		return nil
	})
	if err != nil || out.ID != r.ID || m.writes != 0 || m.events != 0 || m.finished != 0 {
		t.Fatal("completed receipt was not read-only", out, err)
	}
}
