package opsstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
)

type CreditReadTransactions interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

func NewCreditQueries(auth CreditReadTransactions, session identity.Session, clock kernel.Clock) *ops.CreditQueries {
	if auth == nil {
		return ops.NewCreditQueries(nil, session.UserID, clock)
	}
	return ops.NewCreditQueries(func(ctx context.Context, permission string, fn func(ops.CreditReader) error) error {
		return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, _ string) error { return fn(New(tx)) })
	}, session.UserID, clock)
}
func (s *Store) CreditHistory(ctx context.Context, wid string, after *ops.CreditPosition, limit int, sources bool) ([]ops.CreditReceipt, error) {
	query := `SELECT c.document FROM ops_credit_requests r JOIN ops_credit_receipts c ON c.request_id=r.id AND c.workspace_id=r.workspace_id WHERE r.workspace_id=$1`
	args := []any{wid}
	if sources {
		query += ` AND r.credits>0 AND r.source_lot_id IS NULL`
	}
	if after != nil {
		query += ` AND (r.created_at,r.id)<($2,$3::uuid)`
		args = append(args, after.CreatedAt, after.ID)
	}
	args = append(args, limit)
	query += ` ORDER BY r.created_at DESC,r.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ops.CreditReceipt{}
	for rows.Next() {
		var raw []byte
		var r ops.CreditReceipt
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &r) != nil {
			return nil, kernel.ErrConflict
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *Store) CreditSourceAvailable(ctx context.Context, wid string, r ops.CreditReceipt) (string, error) {
	lot, found, err := billingstore.New(s.tx).OperationalLotSnapshot(ctx, wid, r.Posting.LotID)
	if err != nil {
		return "", err
	}
	expected := "grant"
	if r.Request.Input.Kind == "adjustment" {
		expected = "adjustment"
	}
	if !found || lot.WorkspaceID != wid || lot.SourceRef != "ops-credit:"+r.Request.ID || lot.SourceKind != expected || strconv.FormatInt(lot.Amount, 10) != r.Posting.Credits {
		return "", ops.ErrCreditSourceUnavailable
	}
	return strconv.FormatInt(lot.Available, 10), nil
}

var _ ops.CreditReader = (*Store)(nil)
