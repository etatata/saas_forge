package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"errors"
)

func (s *Store) ReadOperationalLot(ctx context.Context, wid, id string) (billing.OperationalLot, bool, error) {
	return s.readOperationalLot(ctx, wid, id, true)
}

// OperationalLotSnapshot reads current metadata without acquiring a write lock;
// the posting path always locks and revalidates before changing availability.
func (s *Store) OperationalLotSnapshot(ctx context.Context, wid, id string) (billing.OperationalLot, bool, error) {
	return s.readOperationalLot(ctx, wid, id, false)
}
func (s *Store) readOperationalLot(ctx context.Context, wid, id string, lock bool) (billing.OperationalLot, bool, error) {
	var out billing.OperationalLot
	query := `SELECT id::text,workspace_id::text,source_kind,source_ref,amount,available_amount FROM billing_credit_grant_lots WHERE workspace_id=$1 AND id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	err := s.tx.QueryRowContext(ctx, query, wid, id).Scan(&out.ID, &out.WorkspaceID, &out.SourceKind, &out.SourceRef, &out.Amount, &out.Available)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}

var _ billing.OperationalCreditStore = (*Store)(nil)
