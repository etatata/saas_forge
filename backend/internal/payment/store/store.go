// Package store persists payment orders and provider webhook events.
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type Store struct{ q Querier }

var _ paymentusecase.Repository = (*Store)(nil)

type OrderInput = paymentusecase.OrderInput
type Order = paymentusecase.OrderRecord
type WebhookInput = paymentusecase.WebhookInput

func New(q Querier) *Store { return &Store{q: q} }

func (s *Store) CreateOrder(ctx context.Context, input OrderInput) (Order, error) {
	if s == nil || s.q == nil {
		return Order{}, errors.New("payment repository is required")
	}
	if input.WorkspaceID == "" || input.Provider == "" || input.IdempotencyKey == "" || input.Currency == "" || input.AmountMinor < 0 {
		return Order{}, errors.New("payment order fields are required")
	}
	var order Order
	err := s.q.QueryRow(ctx, `
		INSERT INTO payment_orders (workspace_id, plan_id, provider, idempotency_key, status, amount_minor, currency)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, 'pending', $5, $6)
		ON CONFLICT (idempotency_key) DO UPDATE SET id = payment_orders.id
		RETURNING id::text, workspace_id::text, COALESCE(plan_id::text, ''), provider, status, amount_minor, currency`,
		input.WorkspaceID, input.PlanID, input.Provider, input.IdempotencyKey, input.AmountMinor, input.Currency,
	).Scan(&order.ID, &order.WorkspaceID, &order.PlanID, &order.Provider, &order.Status, &order.AmountMinor, &order.Currency)
	return order, err
}

func (s *Store) RecordWebhook(ctx context.Context, input WebhookInput) (bool, error) {
	if s == nil || s.q == nil {
		return false, errors.New("payment repository is required")
	}
	if input.Provider == "" || input.EventID == "" || len(input.Payload) == 0 || !json.Valid(input.Payload) {
		return false, errors.New("payment webhook fields are required")
	}
	var inserted bool
	err := s.q.QueryRow(ctx, `
		WITH inserted AS (
			INSERT INTO payment_webhook_events (provider, provider_event_id, payload)
			VALUES ($1, $2, $3::jsonb)
			ON CONFLICT (provider, provider_event_id) DO NOTHING
			RETURNING true AS inserted
		)
		SELECT inserted FROM inserted
		UNION ALL
		SELECT false
		WHERE EXISTS (SELECT 1 FROM payment_webhook_events WHERE provider = $1 AND provider_event_id = $2)
		LIMIT 1`, input.Provider, input.EventID, input.Payload).Scan(&inserted)
	return inserted, err
}

func (s *Store) MarkWebhookProcessed(ctx context.Context, provider, eventID string) error {
	if s == nil || s.q == nil {
		return errors.New("payment repository is required")
	}
	if provider == "" || eventID == "" {
		return errors.New("payment webhook identity is required")
	}
	_, err := s.q.Exec(ctx, `UPDATE payment_webhook_events SET processed_at = now() WHERE provider = $1 AND provider_event_id = $2`, provider, eventID)
	return err
}

func (s *Store) UpdateOrderStatus(ctx context.Context, orderID, status, providerOrderID string) error {
	if s == nil || s.q == nil {
		return errors.New("payment repository is required")
	}
	if orderID == "" || status == "" {
		return errors.New("payment order status is required")
	}
	_, err := s.q.Exec(ctx, `UPDATE payment_orders SET status = $2, provider_order_id = NULLIF($3, '') WHERE id = $1::uuid`, orderID, status, providerOrderID)
	return err
}

func (s *Store) ListPending(ctx context.Context, provider string) ([]Order, error) {
	if s == nil || s.q == nil {
		return nil, errors.New("payment repository is required")
	}
	if provider == "" {
		return nil, errors.New("payment provider is required")
	}
	rows, err := s.q.Query(ctx, `SELECT id::text, workspace_id::text, COALESCE(plan_id::text, ''), provider, status, amount_minor, currency FROM payment_orders WHERE provider = $1 AND status = 'pending' ORDER BY created_at, id`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var orders []Order
	for rows.Next() {
		var order Order
		if err := rows.Scan(&order.ID, &order.WorkspaceID, &order.PlanID, &order.Provider, &order.Status, &order.AmountMinor, &order.Currency); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}
