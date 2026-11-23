package billing

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

type CostLedgerLink struct{ WorkspaceID, EventID, UnitID, LedgerID string }
type CostLedgerStore interface {
	CostStore
	FindCostEventByID(context.Context, string, string) (CostEvent, bool, error)
	FindCostLedger(context.Context, string, string) (CostLedger, bool, error)
	HasCostAllocatedUnit(context.Context, string, string, string) (bool, error)
	InsertCostLedgerLink(context.Context, CostLedgerLink, time.Time) error
}

// LinkCostLedgerTx relates the original posting once; it does not apportion or
// copy Credits into each cost row, and never appends a wallet transaction.
func LinkCostLedgerTx(ctx context.Context, store CostLedgerStore, in CostLedgerLink) error {
	if store == nil {
		return ErrUnavailable
	}
	for _, id := range []string{in.WorkspaceID, in.EventID, in.UnitID, in.LedgerID} {
		if !quoteIdentity.MatchString(id) {
			return kernel.ErrInvalid
		}
	}
	event, found, err := store.FindCostEventByID(ctx, in.WorkspaceID, in.EventID)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrNotFound
	}
	if err := store.LockCostIdentity(ctx, event.Origin, ""); err != nil {
		return err
	}
	ledger, found, err := store.FindCostLedger(ctx, in.WorkspaceID, in.LedgerID)
	if err != nil {
		return err
	}
	if !found || ledger.WorkspaceID != in.WorkspaceID || ledger.UnitID != in.UnitID || ledger.Amount <= 0 || (ledger.Kind != "generation_settle" && ledger.Kind != "generation_refund") {
		return kernel.ErrConflict
	}
	if event.Origin.UnitID != in.UnitID {
		found, err := store.HasCostAllocatedUnit(ctx, in.WorkspaceID, in.EventID, in.UnitID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrConflict
		}
	}
	at, err := store.CostNow(ctx)
	if err != nil {
		return err
	}
	if at.IsZero() {
		return ErrUnavailable
	}
	return store.InsertCostLedgerLink(ctx, in, at.UTC().Truncate(time.Microsecond))
}
