package workflow

import (
	"context"
	"math"
	"time"

	"dianying.local/backend/internal/kernel"
)

type JobDeferralInput struct {
	ID, Reason string
	NextRunAt  time.Time
}
type JobDeferral struct {
	ID, WorkspaceID, RunID, JobID, VideoTaskID, RequestID, OwnerID, Reason string
	Fence                                                                  int64
	RequestedRunAt, NextRunAt, CreatedAt, LeaseUntil                       time.Time
}
type JobDeferralReader interface {
	FindJobDeferral(context.Context, string, string, int64) (JobDeferral, bool, error)
}
type DeferralStore interface {
	JobDeferralReader
	LockJob(context.Context, string, string) (LeaseFact, error)
	DBNow(context.Context) (time.Time, error)
	InsertJobDeferral(context.Context, JobDeferral) error
	DeferJob(context.Context, JobProof, time.Time) error
}

type DeferralTransactions func(context.Context, func(DeferralStore) error) error

func (s *Leases) WithDeferralTransactions(within DeferralTransactions) *Leases {
	if s == nil {
		return nil
	}
	bound := *s
	bound.deferWithin = within
	return &bound
}

func ValidJobDeferralReason(reason string) bool {
	return reason == "account_wait" || reason == "external_wait" || reason == "reconciling"
}

func DeferJobTx(ctx context.Context, s DeferralStore, p JobProof, in JobDeferralInput) (JobDeferral, error) {
	if s == nil || !validProof(p) || !runUUID.MatchString(in.ID) || !ValidJobDeferralReason(in.Reason) || in.NextRunAt.IsZero() {
		return JobDeferral{}, kernel.ErrInvalid
	}
	in.NextRunAt = in.NextRunAt.UTC().Truncate(time.Microsecond)
	f, e := s.LockJob(ctx, p.WorkspaceID, p.JobID)
	if e != nil {
		return JobDeferral{}, e
	}
	if f.Job.Fence != p.Fence {
		return JobDeferral{}, ErrLeaseLost
	}
	if old, found, e := s.FindJobDeferral(ctx, p.WorkspaceID, p.JobID, p.Fence); e != nil {
		return JobDeferral{}, e
	} else if found {
		if old.OwnerID != p.OwnerID || f.Status != "queued" || f.Job.OwnerID != "" || !f.Job.LeaseUntil.IsZero() || !f.NextRunAt.Equal(old.NextRunAt) {
			return JobDeferral{}, ErrLeaseLost
		}
		if old.ID != in.ID || old.Reason != in.Reason || !old.RequestedRunAt.Equal(in.NextRunAt) {
			return JobDeferral{}, kernel.ErrConflict
		}
		return old, nil
	}
	at, e := leaseNow(ctx, s)
	if e != nil {
		return JobDeferral{}, e
	}
	if !liveLease(f, p, at) {
		return JobDeferral{}, ErrLeaseLost
	}
	if p.Fence == math.MaxInt64 {
		return JobDeferral{}, kernel.ErrConflict
	}
	if in.NextRunAt.After(at.Add(24 * time.Hour)) {
		return JobDeferral{}, kernel.ErrInvalid
	}
	next := in.NextRunAt
	if next.Before(at) {
		next = at
	}
	r := JobDeferral{ID: in.ID, WorkspaceID: p.WorkspaceID, RunID: f.Job.RunID, JobID: p.JobID, VideoTaskID: f.Job.VideoTaskID, RequestID: f.Job.RequestID, OwnerID: p.OwnerID, Fence: p.Fence, Reason: in.Reason, RequestedRunAt: in.NextRunAt, NextRunAt: next, CreatedAt: at, LeaseUntil: f.Job.LeaseUntil}
	if e = s.InsertJobDeferral(ctx, r); e != nil {
		return JobDeferral{}, e
	}
	at, e = leaseNow(ctx, s)
	if e != nil {
		return JobDeferral{}, e
	}
	if !liveLease(f, p, at) {
		return JobDeferral{}, ErrLeaseLost
	}
	if e = s.DeferJob(ctx, p, next); e != nil {
		return JobDeferral{}, e
	}
	return r, nil
}

// Defer commits a bounded wait, not a technical result. An unsupported store
// fails closed instead of relying on lease expiry as an implicit scheduler.
func (s *Leases) Defer(ctx context.Context, p JobProof, in JobDeferralInput) (JobDeferral, error) {
	if s == nil || s.deferWithin == nil {
		return JobDeferral{}, ErrLeasingUnavailable
	}
	var r JobDeferral
	e := s.deferWithin(ctx, func(store DeferralStore) error {
		var e error
		r, e = DeferJobTx(ctx, store, p, in)
		return e
	})
	if e != nil {
		return JobDeferral{}, e
	}
	return r, nil
}
