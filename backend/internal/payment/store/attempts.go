package paymentstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/payment"
)

func (s *SQLStore) InsertAttempt(ctx context.Context, a payment.Attempt) error {
	if s == nil || s.tx == nil || a.ID == "" || a.OrderID == "" || a.WorkspaceID == "" || a.Provider == "" || a.RequestKey == "" || a.AmountMinor <= 0 || (a.Currency != payment.CNY && a.Currency != payment.USD) || a.Status != payment.AttemptPending || a.CreatedAt.IsZero() || a.UpdatedAt.IsZero() {
		return payment.ErrInvalid
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO payment_attempts(id,order_id,workspace_id,provider,request_key,currency,amount_minor,status,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, a.ID, a.OrderID, a.WorkspaceID, a.Provider, a.RequestKey, a.Currency, a.AmountMinor, a.Status, a.CreatedAt, a.UpdatedAt)
	return err
}

func (s *SQLStore) ReadAttempt(ctx context.Context, workspaceID, id string, lock bool) (payment.Attempt, error) {
	if s == nil || s.tx == nil || workspaceID == "" || id == "" {
		return payment.Attempt{}, payment.ErrInvalid
	}
	q := `SELECT id::text,order_id::text,workspace_id::text,provider,request_key,currency,amount_minor,status,COALESCE(provider_trade_id,''),created_at,updated_at FROM payment_attempts WHERE workspace_id=$1 AND id=$2`
	if lock {
		q += ` FOR UPDATE`
	}
	var a payment.Attempt
	err := s.tx.QueryRowContext(ctx, q, workspaceID, id).Scan(&a.ID, &a.OrderID, &a.WorkspaceID, &a.Provider, &a.RequestKey, &a.Currency, &a.AmountMinor, &a.Status, &a.ProviderTrade, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return payment.Attempt{}, payment.ErrNotFound
	}
	return a, err
}

func (s *SQLStore) MarkAttempt(ctx context.Context, workspaceID, id string, status payment.AttemptStatus, trade string, at time.Time) error {
	if s == nil || s.tx == nil || workspaceID == "" || id == "" || at.IsZero() || (status != payment.AttemptUnknown && status != payment.AttemptSucceeded && status != payment.AttemptFailed && status != payment.AttemptLateSuccess) {
		return payment.ErrInvalid
	}
	if (status == payment.AttemptSucceeded || status == payment.AttemptLateSuccess) && trade == "" {
		return payment.ErrInvalid
	}
	result, err := s.tx.ExecContext(ctx, `UPDATE payment_attempts SET status=$4,provider_trade_id=NULLIF($5,''),updated_at=$6 WHERE workspace_id=$1 AND id=$2 AND status IN ('pending','unknown')`, workspaceID, id, status, trade, at)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return payment.ErrConflict
	}
	return nil
}
