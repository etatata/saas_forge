package workflow

import (
	"context"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/kernel"
)

// ExecutionCommand contains only the frozen command associated with a leased
// job. Actual provider and media execution is registered separately.
type ExecutionCommand struct {
	SampleContinuation *SampleContinuation
	WaitRecovery       *TaskWaitRecoveryCommand
	ProjectID          string
	RepairID           string
	Storyboard         json.RawMessage
	Production         ProductionScope
	Node               *DAGNodeSpec
	GraphID            string
	Cycle              int64
}

// NormalizeJobRoutes uses the same pair validation as the lease claimant.
func NormalizeJobRoutes(routes []JobRoute) ([]JobRoute, error) { return normalizedRoutes(routes) }

type ExecutionIdentityStore interface {
	LockJob(context.Context, string, string) (LeaseFact, error)
	FindJobResult(context.Context, string, string) (JobResult, bool, error)
	JobDeferralReader
	DBNow(context.Context) (time.Time, error)
}

type ExecutionInputStore interface {
	ExecutionIdentityStore
	ReadExecutionCommand(context.Context, LeasedJob) (ExecutionCommand, error)
}

// RequireExecutionLeaseTx validates both the live proof and the immutable
// identities before composition can read private source in the same transaction.
func RequireExecutionLeaseTx(ctx context.Context, s ExecutionIdentityStore, j LeasedJob) error {
	if err := RequireExecutionIdentityTx(ctx, s, j); err != nil {
		return err
	}
	f, err := s.LockJob(ctx, j.WorkspaceID, j.JobID)
	if err != nil {
		return err
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return err
	}
	if !liveLease(f, j.Proof(), at) {
		return ErrLeaseLost
	}
	return nil
}

// RequireExecutionIdentityTx also accepts exact original completion/wait
// receipts after clearing the owner. This never grants a live execution lease.
func RequireExecutionIdentityTx(ctx context.Context, s ExecutionIdentityStore, j LeasedJob) error {
	if s == nil || !validProof(j.Proof()) {
		return kernel.ErrInvalid
	}
	f, err := s.LockJob(ctx, j.WorkspaceID, j.JobID)
	if err != nil {
		return err
	}
	actual := f.Job
	if f.Status == "succeeded" || f.Status == "failed" {
		r, found, err := s.FindJobResult(ctx, j.WorkspaceID, j.JobID)
		if err != nil {
			return err
		}
		if !found || r.OwnerID != j.OwnerID || r.Fence != j.Fence {
			return ErrLeaseLost
		}
		// Finishing clears the mutable owner/deadline; the immutable result
		// preserves the original proof used by an exact receipt replay.
		actual.OwnerID = j.OwnerID
	} else if f.Status == "queued" && f.Job.Fence == j.Fence {
		r, found, err := s.FindJobDeferral(ctx, j.WorkspaceID, j.JobID, j.Fence)
		if err != nil {
			return err
		}
		if !found || r.OwnerID != j.OwnerID {
			return ErrLeaseLost
		}
		// Only an exact wait receipt may replay after clearing the owner.
		// RequireExecutionLeaseTx still rejects all queued jobs for input/POST.
		actual.OwnerID = j.OwnerID
	} else if f.Job.Proof() != j.Proof() {
		return ErrLeaseLost
	}
	// A heartbeat may have extended the deadline since the claim returned.
	actual.LeaseUntil = j.LeaseUntil
	if actual != j {
		return kernel.ErrConflict
	}
	return nil
}

func ExecutionCommandTx(ctx context.Context, s ExecutionInputStore, j LeasedJob) (ExecutionCommand, error) {
	if err := RequireExecutionLeaseTx(ctx, s, j); err != nil {
		return ExecutionCommand{}, err
	}
	return s.ReadExecutionCommand(ctx, j)
}
