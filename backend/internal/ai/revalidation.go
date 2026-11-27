package ai

import (
	"context"
	"saasforge.local/backend/internal/kernel"
)

type ExecutionBudgetAmendment struct {
	ID, Reference, EvidenceDigest, Reason string
	ExpectedCalls, MaxCalls               int64
}
type ExecutionBudgetAmendmentStore interface {
	ExecutionBudgetStore
	FindBudgetAmendment(context.Context, string) (ExecutionBudgetAmendment, bool, error)
	InsertBudgetAmendment(context.Context, ExecutionBudgetAmendment) error
}

// An amendment raises only the absolute call cap. Original money, initial
// usage, profile and reservations remain immutable and are counted unchanged.
func AmendExecutionBudgetTx(ctx context.Context, s ExecutionBudgetAmendmentStore, p ExecutionBudgetPolicy, a ExecutionBudgetAmendment) error {
	if s == nil || !attemptUUID.MatchString(a.ID) || a.Reference != p.Reference || len(a.EvidenceDigest) != 64 || !metadataHex.MatchString(a.EvidenceDigest) || a.Reason != "product-facts-revalidation-v2" || a.ExpectedCalls < 1 || a.MaxCalls != a.ExpectedCalls+2 || a.MaxCalls <= p.MaxCalls {
		return kernel.ErrInvalid
	}
	saved, used, e := s.LockExecutionBudget(ctx, p)
	if e != nil {
		return e
	}
	old, found, e := s.FindBudgetAmendment(ctx, a.ID)
	if e != nil {
		return e
	}
	if found {
		if old != a {
			return kernel.ErrConflict
		}
		return nil
	}
	if saved != p || used.Calls != a.ExpectedCalls {
		return kernel.ErrConflict
	}
	return s.InsertBudgetAmendment(ctx, a)
}

type ValidationArtifact struct {
	WorkspaceID, AttemptID, SourceOutputID, SHA256, Kind string
	ByteSize                                             int64
}
