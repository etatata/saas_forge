// Package store contains the PostgreSQL adapter for the credits ledger.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/credits"
)

var ErrIdempotencyConflict = errors.New("credit idempotency payload conflicts with existing entry")

func sameJSON(left, right []byte) bool {
	var normalizedLeft, normalizedRight bytes.Buffer
	if err := json.Compact(&normalizedLeft, left); err != nil {
		return false
	}
	if err := json.Compact(&normalizedRight, right); err != nil {
		return false
	}
	return bytes.Equal(normalizedLeft.Bytes(), normalizedRight.Bytes())
}

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct{ q Querier }

func New(q Querier) *Store { return &Store{q: q} }

func (s *Store) Append(ctx context.Context, workspaceID string, amount int64, reason, idempotencyKey string, metadata ...[]byte) (credits.Entry, error) {
	if s == nil || s.q == nil {
		return credits.Entry{}, errors.New("credits repository is required")
	}
	if workspaceID == "" || reason == "" || idempotencyKey == "" {
		return credits.Entry{}, errors.New("credit entry fields are required")
	}
	var rawMetadata []byte
	if len(metadata) > 0 {
		rawMetadata = metadata[0]
	}
	if len(rawMetadata) == 0 {
		rawMetadata = []byte(`{}`)
	}
	if !json.Valid(rawMetadata) {
		return credits.Entry{}, errors.New("credit metadata must be valid JSON")
	}
	var entry credits.Entry
	var storedMetadata []byte
	var inserted bool
	err := s.q.QueryRow(ctx, `
		WITH existing AS (
			SELECT id::text, workspace_id::text, amount, reason, idempotency_key, metadata, false AS inserted
			FROM credit_ledger WHERE idempotency_key = $4
		), account AS (
			UPDATE credit_accounts
			SET balance = balance + $2, updated_at = now()
			WHERE workspace_id = $1
			  AND balance + $2 >= 0
			  AND NOT EXISTS (SELECT 1 FROM existing)
			RETURNING workspace_id
		), inserted AS (
			INSERT INTO credit_ledger (workspace_id, amount, reason, idempotency_key, metadata)
			SELECT $1::uuid, $2, $3, $4, $5::jsonb FROM account
			RETURNING id::text, workspace_id::text, amount, reason, idempotency_key, metadata, true AS inserted
		)
		SELECT id, workspace_id, amount, reason, idempotency_key, metadata, inserted FROM inserted
		UNION ALL
		SELECT id, workspace_id, amount, reason, idempotency_key, metadata, inserted FROM existing`,
		workspaceID, amount, reason, idempotencyKey, rawMetadata,
	).Scan(&entry.ID, &entry.WorkspaceID, &entry.Amount, &entry.Reason, &entry.IdempotencyKey, &storedMetadata, &inserted)
	if errors.Is(err, pgx.ErrNoRows) {
		return credits.Entry{}, credits.ErrInsufficient
	}
	if err != nil {
		return credits.Entry{}, err
	}
	if !inserted && (entry.WorkspaceID != workspaceID || entry.Amount != amount || entry.Reason != reason || !sameJSON(storedMetadata, rawMetadata)) {
		return credits.Entry{}, ErrIdempotencyConflict
	}
	entry.Metadata = storedMetadata
	return entry, nil
}

func (s *Store) Recompute(ctx context.Context, workspaceID string) (int64, error) {
	if workspaceID == "" {
		return 0, errors.New("workspace ID is required")
	}
	var total int64
	err := s.q.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0) FROM credit_ledger WHERE workspace_id = $1`, workspaceID).Scan(&total)
	return total, err
}

func (s *Store) AdjustCredits(ctx context.Context, workspaceID string, amount int64, reason, idempotencyKey string) error {
	_, err := s.Append(ctx, workspaceID, amount, reason, idempotencyKey)
	return err
}

func (s *Store) Reserve(ctx context.Context, tx pgx.Tx, workspaceID string, amount int64, idempotencyKey string, metadata []byte) (credits.Reservation, error) {
	if tx == nil || workspaceID == "" || amount <= 0 || idempotencyKey == "" {
		return credits.Reservation{}, errors.New("credit reservation fields are required")
	}
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	var reservation credits.Reservation
	var storedMetadata []byte
	var created bool
	err := tx.QueryRow(ctx, `
		WITH existing AS (
			SELECT id::text, workspace_id::text, amount, status, metadata FROM credit_reservations WHERE idempotency_key = $3
		), locked AS (
			SELECT workspace_id FROM credit_accounts
			WHERE workspace_id = $1 AND balance >= $2 FOR UPDATE
		), created AS (
			INSERT INTO credit_reservations (workspace_id, amount, status, idempotency_key, metadata)
			SELECT $1::uuid, $2, 'reserved', $3, $4::jsonb FROM locked
			ON CONFLICT (idempotency_key) DO NOTHING
			RETURNING id::text, workspace_id::text, amount, status, metadata, true AS created
		), debited AS (
			UPDATE credit_accounts
			SET balance = balance - $2, updated_at = now()
			WHERE workspace_id = $1 AND EXISTS (SELECT 1 FROM created)
			RETURNING workspace_id
		), ledger AS (
			INSERT INTO credit_ledger (workspace_id, amount, reason, idempotency_key, metadata)
			SELECT $1::uuid, -$2, 'credit_reservation', 'reservation:' || $3, $4::jsonb
			FROM debited
		)
		SELECT id, workspace_id, amount, status, metadata, created FROM created
		UNION ALL
		SELECT id, workspace_id, amount, status, metadata, false FROM existing`,
		workspaceID, amount, idempotencyKey, metadata,
	).Scan(&reservation.ID, &reservation.WorkspaceID, &reservation.Amount, &reservation.Status, &storedMetadata, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent insert may win the idempotency key after this statement's
		// snapshot was established. Re-read the row before reporting insufficiency.
		err = tx.QueryRow(ctx, `SELECT id::text, workspace_id::text, amount, status, metadata FROM credit_reservations WHERE idempotency_key = $1 FOR UPDATE`, idempotencyKey).Scan(&reservation.ID, &reservation.WorkspaceID, &reservation.Amount, &reservation.Status, &storedMetadata)
		if errors.Is(err, pgx.ErrNoRows) {
			return credits.Reservation{}, credits.ErrInsufficient
		}
	}
	if err != nil {
		return credits.Reservation{}, err
	}
	if reservation.WorkspaceID != workspaceID || reservation.Amount != amount || !sameJSON(storedMetadata, metadata) {
		return credits.Reservation{}, ErrIdempotencyConflict
	}
	if !created {
		return reservation, nil
	}
	return reservation, nil
}

func (s *Store) Settle(ctx context.Context, tx pgx.Tx, reservationID string, actual int64) error {
	if tx == nil || reservationID == "" || actual < 0 {
		return errors.New("credit settlement fields are required")
	}
	var changed int64
	err := tx.QueryRow(ctx, `
		WITH settled AS (
			UPDATE credit_reservations
			SET status = 'settled'
			WHERE id = $1::uuid AND status = 'reserved' AND amount >= $2
			RETURNING workspace_id, amount
		), refunded AS (
			UPDATE credit_accounts AS accounts
			SET balance = accounts.balance + (settled.amount - $2), updated_at = now()
			FROM settled
			WHERE accounts.workspace_id = settled.workspace_id AND settled.amount > $2
			RETURNING accounts.workspace_id, settled.amount - $2 AS amount
		), ledger AS (
			INSERT INTO credit_ledger (workspace_id, amount, reason, idempotency_key, metadata)
			SELECT workspace_id, amount, 'credit_reservation_refund', 'reservation:' || $1 || ':settle', '{}'::jsonb
			FROM refunded
		)
		SELECT COUNT(*) FROM settled`, reservationID, actual).Scan(&changed)
	if err != nil {
		return err
	}
	if changed == 0 {
		return errors.New("credit reservation cannot be settled")
	}
	return nil
}

func (s *Store) Release(ctx context.Context, tx pgx.Tx, reservationID string) error {
	if tx == nil || reservationID == "" {
		return errors.New("credit release fields are required")
	}
	var changed int64
	err := tx.QueryRow(ctx, `
		WITH released AS (
			UPDATE credit_reservations SET status = 'released'
			WHERE id = $1::uuid AND status = 'reserved'
			RETURNING workspace_id, amount
		), refunded AS (
			UPDATE credit_accounts SET balance = balance + released.amount, updated_at = now()
			FROM released WHERE credit_accounts.workspace_id = released.workspace_id
			RETURNING credit_accounts.workspace_id, released.amount
		), ledger AS (
			INSERT INTO credit_ledger (workspace_id, amount, reason, idempotency_key, metadata)
			SELECT workspace_id, amount, 'credit_reservation_release', 'reservation:' || $1 || ':release', '{}'::jsonb
			FROM refunded
		)
		SELECT COUNT(*) FROM released`, reservationID).Scan(&changed)
	if err != nil {
		return err
	}
	if changed == 0 {
		return errors.New("credit reservation cannot be released")
	}
	return nil
}
