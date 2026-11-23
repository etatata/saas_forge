package workflow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"dianying.local/backend/internal/kernel"
)

var ErrLeaseLost = fmt.Errorf("workflow lease lost: %w", kernel.ErrConflict)
var ErrLeasingUnavailable = errors.New("workflow leasing unavailable")

type JobRoute struct{ WorkflowType, Kind string }
type JobProof struct {
	WorkspaceID, JobID, OwnerID string
	Fence                       int64
}
type LeasedJob struct {
	WorkspaceID, RunID, JobID, VideoTaskID, RequestID, WorkflowType, Stage, Kind, OwnerID string
	Fence                                                                                 int64
	LeaseUntil                                                                            time.Time
}

func (j LeasedJob) Proof() JobProof {
	return JobProof{WorkspaceID: j.WorkspaceID, JobID: j.JobID, OwnerID: j.OwnerID, Fence: j.Fence}
}

type LeaseFact struct {
	Job                  LeasedJob
	Status, RunStatus    string
	NextRunAt            time.Time
	JobSchema, RunSchema int
}
type JobCompletion struct{ ID, Status string }
type JobResult struct {
	ID, WorkspaceID, RunID, JobID, VideoTaskID, RequestID, OwnerID, Status string
	Fence                                                                  int64
	CreatedAt, LeaseUntil                                                  time.Time
}
type LeaseStore interface {
	LockNextJob(context.Context, []JobRoute) (LeaseFact, bool, error)
	LockJob(context.Context, string, string) (LeaseFact, error)
	DBNow(context.Context) (time.Time, error)
	AcquireJob(context.Context, int64, LeasedJob) error
	RenewJob(context.Context, LeasedJob) error
	FindJobResult(context.Context, string, string) (JobResult, bool, error)
	InsertJobResult(context.Context, JobResult) error
	AppendJobResult(context.Context, JobResult, time.Time) error
	FinishJob(context.Context, JobProof, string) error
}
type LeaseTransactions func(context.Context, func(LeaseStore) error) error
type Leases struct {
	within      LeaseTransactions
	deferWithin DeferralTransactions
}

func NewLeases(within LeaseTransactions) *Leases { return &Leases{within: within} }

func validTTL(ttl time.Duration) bool {
	return ttl >= time.Millisecond && ttl <= 5*time.Minute && ttl%time.Microsecond == 0
}
func validProof(p JobProof) bool {
	return runUUID.MatchString(p.WorkspaceID) && runUUID.MatchString(p.JobID) && runUUID.MatchString(p.OwnerID) && p.Fence > 0
}
func normalizedRoutes(routes []JobRoute) ([]JobRoute, error) {
	if len(routes) < 1 || len(routes) > 64 {
		return nil, kernel.ErrInvalid
	}
	out := append([]JobRoute(nil), routes...)
	for _, r := range out {
		if !workflowCode.MatchString(r.WorkflowType) || !workflowCode.MatchString(r.Kind) {
			return nil, kernel.ErrInvalid
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkflowType == out[j].WorkflowType {
			return out[i].Kind < out[j].Kind
		}
		return out[i].WorkflowType < out[j].WorkflowType
	})
	unique := out[:0]
	for _, r := range out {
		if len(unique) == 0 || unique[len(unique)-1] != r {
			unique = append(unique, r)
		}
	}
	return unique, nil
}
func activeRun(f LeaseFact) bool {
	return f.JobSchema == 1 && f.RunSchema == 1 && (f.RunStatus == "queued" || f.RunStatus == "running")
}
func liveLease(f LeaseFact, p JobProof, at time.Time) bool {
	return activeRun(f) && f.Status == "running" && f.Job.Proof() == p && f.Job.LeaseUntil.After(at)
}
func leaseNow(ctx context.Context, s interface {
	DBNow(context.Context) (time.Time, error)
}) (time.Time, error) {
	at, err := s.DBNow(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if at.IsZero() {
		return time.Time{}, kernel.ErrInvalid
	}
	return at.UTC().Truncate(time.Microsecond), nil
}

func ClaimJobTx(ctx context.Context, s LeaseStore, owner string, routes []JobRoute, ttl time.Duration) (LeasedJob, bool, error) {
	if s == nil || !runUUID.MatchString(owner) || !validTTL(ttl) {
		return LeasedJob{}, false, kernel.ErrInvalid
	}
	allowed, err := normalizedRoutes(routes)
	if err != nil {
		return LeasedJob{}, false, err
	}
	f, found, err := s.LockNextJob(ctx, allowed)
	if err != nil || !found {
		return LeasedJob{}, false, err
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return LeasedJob{}, false, err
	}
	registered := false
	for _, r := range allowed {
		if r.WorkflowType == f.Job.WorkflowType && r.Kind == f.Job.Kind {
			registered = true
		}
	}
	if !registered || !activeRun(f) || f.Job.Fence == math.MaxInt64 || f.Job.Fence < 0 || f.NextRunAt.After(at) || (f.Status != "queued" && (f.Status != "running" || f.Job.LeaseUntil.After(at))) {
		return LeasedJob{}, false, kernel.ErrConflict
	}
	out := f.Job
	out.OwnerID = owner
	out.Fence++
	out.LeaseUntil = at.Add(ttl)
	if err := s.AcquireJob(ctx, f.Job.Fence, out); err != nil {
		return LeasedJob{}, false, err
	}
	return out, true, nil
}
func HeartbeatJobTx(ctx context.Context, s LeaseStore, p JobProof, ttl time.Duration) (LeasedJob, error) {
	if s == nil || !validProof(p) || !validTTL(ttl) {
		return LeasedJob{}, kernel.ErrInvalid
	}
	f, err := s.LockJob(ctx, p.WorkspaceID, p.JobID)
	if err != nil {
		return LeasedJob{}, err
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return LeasedJob{}, err
	}
	if !liveLease(f, p, at) {
		return LeasedJob{}, ErrLeaseLost
	}
	out := f.Job
	if until := at.Add(ttl); until.After(out.LeaseUntil) {
		out.LeaseUntil = until
	}
	if err := s.RenewJob(ctx, out); err != nil {
		return LeasedJob{}, err
	}
	return out, nil
}

// CompleteJobTx invokes publish inside the same live transaction. It must only
// persist domain facts; external I/O belongs before this result transaction.
// Callers put all business writes in publish and return this operation's error
// as the transaction's final mutable step.
func CompleteJobTx(ctx context.Context, s LeaseStore, p JobProof, in JobCompletion, publish func(context.Context, JobResult) error) (JobResult, error) {
	if s == nil || !validProof(p) || !runUUID.MatchString(in.ID) || (in.Status != "succeeded" && in.Status != "failed") {
		return JobResult{}, kernel.ErrInvalid
	}
	f, err := s.LockJob(ctx, p.WorkspaceID, p.JobID)
	if err != nil {
		return JobResult{}, err
	}
	if previous, found, err := s.FindJobResult(ctx, p.WorkspaceID, p.JobID); err != nil {
		return JobResult{}, err
	} else if found {
		if previous.OwnerID != p.OwnerID || previous.Fence != p.Fence {
			return JobResult{}, ErrLeaseLost
		}
		if previous.ID != in.ID || previous.Status != in.Status {
			return JobResult{}, kernel.ErrConflict
		}
		return previous, nil
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return JobResult{}, err
	}
	if !liveLease(f, p, at) {
		return JobResult{}, ErrLeaseLost
	}
	out := JobResult{ID: in.ID, WorkspaceID: p.WorkspaceID, RunID: f.Job.RunID, JobID: p.JobID, VideoTaskID: f.Job.VideoTaskID, RequestID: f.Job.RequestID, OwnerID: p.OwnerID, Fence: p.Fence, Status: in.Status, CreatedAt: at, LeaseUntil: f.Job.LeaseUntil}
	if err := s.InsertJobResult(ctx, out); err != nil {
		return JobResult{}, err
	}
	if publish != nil {
		if err := publish(ctx, out); err != nil {
			return JobResult{}, err
		}
	}
	at, err = leaseNow(ctx, s)
	if err != nil {
		return JobResult{}, err
	}
	if !liveLease(f, p, at) {
		return JobResult{}, ErrLeaseLost
	}
	if err := s.AppendJobResult(ctx, out, at); err != nil {
		return JobResult{}, err
	}
	if err := s.FinishJob(ctx, p, in.Status); err != nil {
		return JobResult{}, err
	}
	return out, nil
}
func (s *Leases) Claim(ctx context.Context, owner string, routes []JobRoute, ttl time.Duration) (LeasedJob, bool, error) {
	if s == nil || s.within == nil {
		return LeasedJob{}, false, ErrLeasingUnavailable
	}
	var out LeasedJob
	var found bool
	err := s.within(ctx, func(store LeaseStore) error {
		var err error
		out, found, err = ClaimJobTx(ctx, store, owner, routes, ttl)
		return err
	})
	if err != nil {
		return LeasedJob{}, false, err
	}
	return out, found, nil
}
func (s *Leases) Heartbeat(ctx context.Context, p JobProof, ttl time.Duration) (LeasedJob, error) {
	if s == nil || s.within == nil {
		return LeasedJob{}, ErrLeasingUnavailable
	}
	var out LeasedJob
	err := s.within(ctx, func(store LeaseStore) error { var err error; out, err = HeartbeatJobTx(ctx, store, p, ttl); return err })
	if err != nil {
		return LeasedJob{}, err
	}
	return out, nil
}
func (s *Leases) Complete(ctx context.Context, p JobProof, in JobCompletion) (JobResult, error) {
	if s == nil || s.within == nil {
		return JobResult{}, ErrLeasingUnavailable
	}
	var out JobResult
	err := s.within(ctx, func(store LeaseStore) error {
		var err error
		out, err = CompleteJobTx(ctx, store, p, in, nil)
		return err
	})
	if err != nil {
		return JobResult{}, err
	}
	return out, nil
}
