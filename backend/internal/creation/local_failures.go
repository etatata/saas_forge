package creation

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

type LocalFailureIdentity struct {
	TaskID, RequestID, RunID, JobID, ResultID, ReasonCode string
	Fence                                                 int64
}
type LocalExecutionFailure struct {
	LocalFailureIdentity
	OccurredAt, RecordedAt time.Time
}
type LocalFailureInput struct {
	LocalFailureIdentity
	OccurredAt time.Time
}
type LocalFailureStore interface {
	LockExecutionTask(context.Context, string, string) (string, error)
	DBNow(context.Context) (time.Time, error)
	FindLocalFailure(context.Context, string, string) (LocalExecutionFailure, bool, error)
	InsertLocalFailure(context.Context, string, LocalExecutionFailure) error
}

func ValidLocalFailureReason(code string) bool {
	switch code {
	case "EXECUTION_INPUT_INVALID", "EXECUTION_POLICY_BLOCKED", "EXECUTION_DEPENDENCY_UNAVAILABLE", "EXECUTION_PREPARATION_FAILED":
		return true
	}
	return false
}

// RecordLocalFailureTx records a failed job's immutable task association. The
// application must call it inside the live fenced result transaction.
func (s *Service) RecordLocalFailureTx(ctx context.Context, store LocalFailureStore, wid string, in LocalFailureInput) error {
	if s == nil || store == nil || !validOutcomeIDs(wid, in.TaskID, in.RequestID, in.RunID, in.JobID, in.ResultID) || in.Fence <= 0 || !ValidLocalFailureReason(in.ReasonCode) || in.OccurredAt.IsZero() {
		return kernel.ErrInvalid
	}
	in.OccurredAt = in.OccurredAt.UTC().Truncate(time.Microsecond)
	if old, found, err := store.FindLocalFailure(ctx, wid, in.ResultID); err != nil {
		return err
	} else if found {
		if old.LocalFailureIdentity != in.LocalFailureIdentity || !old.OccurredAt.Equal(in.OccurredAt) {
			return kernel.ErrConflict
		}
		return nil
	}
	request, err := store.LockExecutionTask(ctx, wid, in.TaskID)
	if err != nil {
		return err
	}
	if request != in.RequestID {
		return kernel.ErrConflict
	}
	at, err := store.DBNow(ctx)
	if err != nil {
		return err
	}
	if at.IsZero() || at.Before(in.OccurredAt) {
		return kernel.ErrInvalid
	}
	return store.InsertLocalFailure(ctx, wid, LocalExecutionFailure{LocalFailureIdentity: in.LocalFailureIdentity, OccurredAt: in.OccurredAt, RecordedAt: at.UTC().Truncate(time.Microsecond)})
}

func (s *Service) RequireLocalFailureReceiptTx(ctx context.Context, store LocalFailureStore, wid, resultID, reason string) error {
	if s == nil || store == nil || !validOutcomeIDs(wid, resultID) || !ValidLocalFailureReason(reason) {
		return kernel.ErrInvalid
	}
	old, found, err := store.FindLocalFailure(ctx, wid, resultID)
	if err != nil {
		return err
	}
	if !found || old.ReasonCode != reason {
		return kernel.ErrConflict
	}
	return nil
}
