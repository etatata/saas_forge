package workflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type deferralMemory struct {
	*leaseMemory
	receipt     *JobDeferral
	afterInsert func()
	queryErr    error
}

func (m *deferralMemory) FindJobDeferral(context.Context, string, string, int64) (JobDeferral, bool, error) {
	if m.queryErr != nil {
		return JobDeferral{}, false, m.queryErr
	}
	if m.receipt == nil {
		return JobDeferral{}, false, nil
	}
	return *m.receipt, true, nil
}
func (m *deferralMemory) InsertJobDeferral(_ context.Context, r JobDeferral) error {
	m.writes++
	m.receipt = &r
	if m.afterInsert != nil {
		m.afterInsert()
	}
	return nil
}
func (m *deferralMemory) DeferJob(_ context.Context, p JobProof, at time.Time) error {
	m.finished++
	m.fact.Status = "queued"
	m.fact.Job.OwnerID = ""
	m.fact.Job.LeaseUntil = time.Time{}
	m.fact.NextRunAt = at
	return nil
}

func TestJobDeferralRetainsOriginalIdentityAndReplaysWithoutResult(t *testing.T) {
	m := &deferralMemory{leaseMemory: memoryLease()}
	proof := m.fact.Job.Proof()
	in := JobDeferralInput{ID: kernel.NewID(), Reason: "external_wait", NextRunAt: m.now.Add(time.Minute)}
	r, e := DeferJobTx(context.Background(), m, proof, in)
	if e != nil || r.JobID != proof.JobID || r.OwnerID != proof.OwnerID || r.Fence != proof.Fence || m.fact.Status != "queued" || m.fact.Job.OwnerID != "" || !m.fact.Job.LeaseUntil.IsZero() || m.result != nil || m.events != 0 {
		t.Fatal("wait manufactured a result or lost identity", r, e)
	}
	if replay, e := DeferJobTx(context.Background(), m, proof, in); e != nil || replay != r || m.writes != 1 || m.finished != 1 {
		t.Fatal("wait replay changed schedule", replay, e)
	}
	in.NextRunAt = in.NextRunAt.Add(time.Second)
	if _, e = DeferJobTx(context.Background(), m, proof, in); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("wait key changed its payload", e)
	}
}

func TestJobDeferralCannotSurviveLockOrWritePastLease(t *testing.T) {
	for _, during := range []bool{false, true} {
		m := &deferralMemory{leaseMemory: memoryLease()}
		proof := m.fact.Job.Proof()
		in := JobDeferralInput{ID: kernel.NewID(), Reason: "account_wait", NextRunAt: m.now.Add(time.Second)}
		if during {
			m.afterInsert = func() { m.now = m.fact.Job.LeaseUntil }
		} else {
			m.afterLock = func() { m.now = m.fact.Job.LeaseUntil }
		}
		if _, e := DeferJobTx(context.Background(), m, proof, in); !errors.Is(e, ErrLeaseLost) || m.finished != 0 {
			t.Fatal("expired wait released lease", during, e)
		}
	}
}

func TestJobDeferralRejectsOldOwnerAfterNextClaim(t *testing.T) {
	m := &deferralMemory{leaseMemory: memoryLease()}
	proof := m.fact.Job.Proof()
	in := JobDeferralInput{ID: kernel.NewID(), Reason: "reconciling", NextRunAt: m.now.Add(time.Second)}
	if _, e := DeferJobTx(context.Background(), m, proof, in); e != nil {
		t.Fatal(e)
	}
	m.fact.Job.Fence++
	m.fact.Job.OwnerID = kernel.NewID()
	m.fact.Job.LeaseUntil = m.now.Add(time.Minute)
	m.fact.Status = "running"
	if _, e := DeferJobTx(context.Background(), m, proof, in); !errors.Is(e, ErrLeaseLost) {
		t.Fatal("stale deferrer remained authoritative", e)
	}
	if _, e := CompleteJobTx(context.Background(), m, proof, JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, nil); !errors.Is(e, ErrLeaseLost) {
		t.Fatal("stale deferrer published", e)
	}
}

func TestJobDeferralOverdueCheckBecomesReadyWithoutMovingOriginalDeadline(t *testing.T) {
	m := &deferralMemory{leaseMemory: memoryLease()}
	requested := m.now.Add(-time.Second)
	r, e := DeferJobTx(context.Background(), m, m.fact.Job.Proof(), JobDeferralInput{ID: kernel.NewID(), Reason: "reconciling", NextRunAt: requested})
	if e != nil || !r.RequestedRunAt.Equal(requested) || !r.NextRunAt.Equal(m.now) {
		t.Fatal("overdue check was postponed or original time changed", r, e)
	}
}

func TestJobDeferralRejectsMissingUnboundedAndPrivateReasons(t *testing.T) {
	for _, kind := range []string{"zero", "unbounded", "reason"} {
		m := &deferralMemory{leaseMemory: memoryLease()}
		in := JobDeferralInput{ID: kernel.NewID(), Reason: "account_wait", NextRunAt: m.now.Add(time.Second)}
		switch kind {
		case "zero":
			in.NextRunAt = time.Time{}
		case "unbounded":
			in.NextRunAt = m.now.Add(25 * time.Hour)
		case "reason":
			in.Reason = "SYNTHETIC_PRIVATE_PROVIDER_ERROR"
		}
		if _, e := DeferJobTx(context.Background(), m, m.fact.Job.Proof(), in); !errors.Is(e, kernel.ErrInvalid) || m.writes != 0 || m.finished != 0 {
			t.Fatal("invalid wait changed execution", kind, e)
		}
	}
}

func TestDeferralRequiresExplicitTransactionCapability(t *testing.T) {
	m := &deferralMemory{leaseMemory: memoryLease()}
	entered := false
	s := NewLeases(func(ctx context.Context, fn func(LeaseStore) error) error {
		entered = true
		return fn(m)
	})
	_, err := s.Defer(context.Background(), m.fact.Job.Proof(), JobDeferralInput{ID: kernel.NewID(), Reason: "account_wait", NextRunAt: m.now.Add(time.Second)})
	if !errors.Is(err, ErrLeasingUnavailable) || entered || m.writes != 0 {
		t.Fatal("implicit deferral capability entered a transaction", err, entered, m.writes)
	}
}

func TestDeferralExplicitCapabilityPreservesReplayAndQueryFailure(t *testing.T) {
	m := &deferralMemory{leaseMemory: memoryLease()}
	s := NewLeases(nil).WithDeferralTransactions(func(_ context.Context, fn func(DeferralStore) error) error { return fn(m) })
	proof := m.fact.Job.Proof()
	in := JobDeferralInput{ID: kernel.NewID(), Reason: "account_wait", NextRunAt: m.now.Add(time.Second)}
	m.queryErr = errors.New("deferral query failed")
	if out, err := s.Defer(context.Background(), proof, in); !errors.Is(err, m.queryErr) || out.ID != "" || m.writes != 0 || m.finished != 0 {
		t.Fatal("query failure changed scheduling", out, err, m.writes, m.finished)
	}
	m.queryErr = nil
	out, err := s.Defer(context.Background(), proof, in)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := s.Defer(context.Background(), proof, in); err != nil || replay != out || m.writes != 1 || m.finished != 1 || m.result != nil {
		t.Fatal("explicit deferral replay changed identity", replay, err, m.writes, m.finished)
	}
}
