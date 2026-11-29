package ai

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/kernel"
)

var ErrExecutionBudget = errors.New("execution budget exhausted")
var ErrAccountOccupied = errors.New("provider account occupied or uncertain")

// Micros are integer millionths of CNY, conservatively held before any POST.
// Reservations are not an actual provider bill and are never silently refunded.
type ExecutionBudgetPolicy struct {
	ProfileDigest                                      string
	Reference                                          string
	LimitMicros, InitialMicros, MaxCalls, InitialCalls int64
	AccountSlots                                       int
	Provider, AccountRef, Region                       string
}
type ExecutionBudgetUsage struct{ Micros, Calls int64 }
type ExecutionReservation struct {
	WorkspaceID, AttemptID, Reference string
	Micros                            int64
}
type ExecutionBudgetStore interface {
	LockExecutionBudget(context.Context, ExecutionBudgetPolicy) (ExecutionBudgetPolicy, ExecutionBudgetUsage, error)
	FindExecutionReservation(context.Context, string, string) (ExecutionReservation, bool, error)
	AccountExecutionOccupancy(context.Context, string, string, string) (int, bool, error)
	InsertExecutionReservation(context.Context, ExecutionReservation) error
}

func ReserveExecutionTx(ctx context.Context, s ExecutionBudgetStore, p ExecutionBudgetPolicy, r ExecutionReservation) error {
	if s == nil || !validExecutionBudgetPolicy(p) || !attemptUUID.MatchString(r.WorkspaceID) || !attemptUUID.MatchString(r.AttemptID) || r.Reference != p.Reference || r.Micros < 1 || r.Micros > p.LimitMicros {
		return kernel.ErrInvalid
	}
	saved, used, e := s.LockExecutionBudget(ctx, p)
	if e != nil {
		return e
	}
	if saved != p {
		return kernel.ErrConflict
	}
	old, found, e := s.FindExecutionReservation(ctx, r.WorkspaceID, r.AttemptID)
	if e != nil {
		return e
	}
	if found {
		if old != r {
			return kernel.ErrConflict
		}
		return nil
	}
	if used.Calls < 0 || used.Micros < 0 || used.Calls >= p.MaxCalls || used.Micros > p.LimitMicros-r.Micros {
		return ErrExecutionBudget
	}
	slots, unknown, e := s.AccountExecutionOccupancy(ctx, p.Provider, p.AccountRef, p.Region)
	if e != nil {
		return e
	}
	if unknown || slots < 0 || slots >= p.AccountSlots {
		return ErrAccountOccupied
	}
	return s.InsertExecutionReservation(ctx, r)
}

func validExecutionBudgetPolicy(p ExecutionBudgetPolicy) bool {
	return !(!validMetadataHex(p.ProfileDigest, 64) || !attemptAccount.MatchString(p.Reference) || !attemptProvider.MatchString(p.Provider) || !attemptAccount.MatchString(p.AccountRef) || !attemptRegion.MatchString(p.Region) ||
		p.LimitMicros < 1 || p.LimitMicros > 1000000000000 || p.InitialMicros < 0 || p.InitialMicros > p.LimitMicros || p.MaxCalls < 1 || p.MaxCalls > 1000000 || p.InitialCalls < 0 || p.InitialCalls > p.MaxCalls || p.AccountSlots < 1 || p.AccountSlots > 100)
}
