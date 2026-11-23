package billingstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/billing"
)

func (s *Store) FindCostLedger(ctx context.Context, wid, id string) (billing.CostLedger, bool, error) {
	var ledger billing.CostLedger
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,COALESCE(billing_unit_id::text,''),kind,amount FROM billing_ledger WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&ledger.ID, &ledger.WorkspaceID, &ledger.UnitID, &ledger.Kind, &ledger.Amount)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger, false, nil
	}
	return ledger, err == nil, err
}
func (s *Store) HasCostAllocatedUnit(ctx context.Context, wid, event, unit string) (bool, error) {
	var found bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_cost_allocation_shares WHERE workspace_id=$1 AND event_id=$2 AND unit_id=$3)`, wid, event, unit).Scan(&found)
	return found, err
}
func (s *Store) InsertCostLedgerLink(ctx context.Context, in billing.CostLedgerLink, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_cost_unit_links(workspace_id,event_id,unit_id,ledger_id,linked_at) VALUES($1,$2,$3,$4,$5) ON CONFLICT(workspace_id,event_id,ledger_id) DO NOTHING`, in.WorkspaceID, in.EventID, in.UnitID, in.LedgerID, at)
	return costError(err)
}

var _ billing.CostLedgerStore = (*Store)(nil)
