// Package store contains the PostgreSQL subscription repository.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	usecase "saasforge.local/backend/internal/subscription/usecase"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct{ q Querier }

var _ usecase.Repository = (*Store)(nil)

func New(q Querier) *Store { return &Store{q: q} }

func (s *Store) Create(ctx context.Context, input usecase.StartInput) (usecase.Subscription, error) {
	if s == nil || s.q == nil {
		return usecase.Subscription{}, errors.New("subscription repository is required")
	}
	if input.WorkspaceID == "" || input.PlanKey == "" || input.Provider == "" || input.Status == "" {
		return usecase.Subscription{}, errors.New("subscription start fields are required")
	}
	var result usecase.Subscription
	periodEnd := ""
	if !input.PeriodEnd.IsZero() {
		periodEnd = input.PeriodEnd.UTC().Format(time.RFC3339Nano)
	}
	err := s.q.QueryRow(ctx, `
		INSERT INTO subscriptions (workspace_id, plan_id, provider, provider_subscription_id, status, current_period_end)
		SELECT $1::uuid, p.id, $3, NULLIF($4, ''), $5, NULLIF($6, '')::timestamptz
		FROM plans p WHERE p.key = $2
		ON CONFLICT (provider_subscription_id) DO UPDATE SET id = subscriptions.id
		RETURNING id::text, workspace_id::text, (SELECT key FROM plans WHERE id = subscriptions.plan_id), provider,
		          COALESCE(provider_subscription_id, ''), status, COALESCE(current_period_end, 'epoch'::timestamptz)`,
		input.WorkspaceID, input.PlanKey, input.Provider, input.ProviderSubscriptionID, input.Status, periodEnd,
	).Scan(&result.ID, &result.WorkspaceID, &result.PlanKey, &result.Provider, &result.ProviderSubscriptionID, &result.Status, &result.PeriodEnd)
	return result, err
}

func (s *Store) Get(ctx context.Context, id string) (usecase.Subscription, error) {
	if s == nil || s.q == nil {
		return usecase.Subscription{}, errors.New("subscription repository is required")
	}
	if id == "" {
		return usecase.Subscription{}, errors.New("subscription ID is required")
	}
	var result usecase.Subscription
	err := s.q.QueryRow(ctx, `
		SELECT s.id::text, s.workspace_id::text, p.key, s.provider,
		       COALESCE(s.provider_subscription_id, ''), s.status,
		       COALESCE(s.current_period_end, 'epoch'::timestamptz)
		FROM subscriptions s JOIN plans p ON p.id = s.plan_id
		WHERE s.id = $1::uuid`, id).
		Scan(&result.ID, &result.WorkspaceID, &result.PlanKey, &result.Provider, &result.ProviderSubscriptionID, &result.Status, &result.PeriodEnd)
	return result, err
}

// GetForWorkspace returns the most recently updated subscription visible to a
// workspace. It is intentionally separate from usecase.Repository because
// subscription lifecycle operations remain keyed by subscription ID.
func (s *Store) GetForWorkspace(ctx context.Context, workspaceID string) (usecase.Subscription, error) {
	if s == nil || s.q == nil {
		return usecase.Subscription{}, errors.New("subscription repository is required")
	}
	if workspaceID == "" {
		return usecase.Subscription{}, errors.New("workspace ID is required")
	}
	var result usecase.Subscription
	err := s.q.QueryRow(ctx, `
		SELECT s.id::text, s.workspace_id::text, p.key, s.provider,
		       COALESCE(s.provider_subscription_id, ''), s.status,
		       COALESCE(s.current_period_end, 'epoch'::timestamptz)
		FROM subscriptions s JOIN plans p ON p.id = s.plan_id
		WHERE s.workspace_id = $1::uuid
		ORDER BY s.updated_at DESC, s.id DESC
		LIMIT 1`, workspaceID).
		Scan(&result.ID, &result.WorkspaceID, &result.PlanKey, &result.Provider, &result.ProviderSubscriptionID, &result.Status, &result.PeriodEnd)
	return result, err
}

func (s *Store) UpdateStatus(ctx context.Context, id, status string, periodEnd time.Time) error {
	if s == nil || s.q == nil {
		return errors.New("subscription repository is required")
	}
	if id == "" || status == "" {
		return errors.New("subscription status fields are required")
	}
	period := ""
	if !periodEnd.IsZero() {
		period = periodEnd.UTC().Format(time.RFC3339Nano)
	}
	_, err := s.q.Exec(ctx, `
		UPDATE subscriptions
		SET status = $2,
		    current_period_end = CASE WHEN NULLIF($3, '') IS NULL THEN current_period_end ELSE $3::timestamptz END,
		    updated_at = now()
		WHERE id = $1::uuid`, id, status, period)
	return err
}
