package paymentstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/payment"
)

// SQLStore persists payment-owned order snapshots. It deliberately exposes
// only payment tables and leaves catalog publication to catalog.Store.
type SQLStore struct{ tx *sql.Tx }

func NewSQLStore(tx *sql.Tx) (*SQLStore, error) {
	if tx == nil {
		return nil, payment.ErrInvalid
	}
	return &SQLStore{tx: tx}, nil
}

func (s *SQLStore) InsertOrder(ctx context.Context, o payment.Order) error {
	if s == nil || s.tx == nil || o.ID == "" || o.WorkspaceID == "" || o.AccountID == "" || o.PackageCode == "" || o.Price.ID == "" || o.Price.Version <= 0 || o.Price.AmountMinor <= 0 || o.Price.Credits <= 0 || o.Price.ValidUntil.IsZero() || o.Status != payment.OrderPending || o.CreatedAt.IsZero() {
		return payment.ErrInvalid
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO payment_orders(id,workspace_id,account_id,package_code,price_version_id,price_version,currency,amount_minor,credits,status,expires_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, o.ID, o.WorkspaceID, o.AccountID, o.PackageCode, o.Price.ID, o.Price.Version, o.Price.Currency, o.Price.AmountMinor, o.Price.Credits, o.Status, o.Price.ValidUntil, o.CreatedAt)
	return err
}

func (s *SQLStore) ReadOrder(ctx context.Context, workspaceID, id string, lock bool) (payment.Order, error) {
	if s == nil || s.tx == nil || workspaceID == "" || id == "" {
		return payment.Order{}, payment.ErrInvalid
	}
	q := `SELECT id::text,workspace_id::text,account_id::text,package_code,price_version_id::text,price_version,currency,amount_minor,credits,status,expires_at,created_at,paid_at FROM payment_orders WHERE workspace_id=$1 AND id=$2`
	if lock {
		q += ` FOR UPDATE`
	}
	var o payment.Order
	var version, amount, credits int64
	err := s.tx.QueryRowContext(ctx, q, workspaceID, id).Scan(&o.ID, &o.WorkspaceID, &o.AccountID, &o.PackageCode, &o.Price.ID, &version, &o.Price.Currency, &amount, &credits, &o.Status, &o.Price.ValidUntil, &o.CreatedAt, &o.PaidAt)
	if errors.Is(err, sql.ErrNoRows) {
		return payment.Order{}, payment.ErrNotFound
	}
	o.Price.PackageCode, o.Price.Version, o.Price.AmountMinor, o.Price.Credits = o.PackageCode, version, amount, credits
	return o, err
}

func (s *SQLStore) MarkPaid(ctx context.Context, workspaceID, id string, at time.Time) error {
	if s == nil || s.tx == nil || workspaceID == "" || id == "" || at.IsZero() {
		return payment.ErrInvalid
	}
	result, err := s.tx.ExecContext(ctx, `UPDATE payment_orders SET status='paid',paid_at=$3 WHERE workspace_id=$1 AND id=$2 AND status='pending'`, workspaceID, id, at)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		if err != nil {
			return err
		}
		return payment.ErrConflict
	}
	return nil
}
