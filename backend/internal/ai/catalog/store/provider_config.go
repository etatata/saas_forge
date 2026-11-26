// Package store contains canonical PostgreSQL repositories for the AI catalog.
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

type PgxQuerier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type ProviderConfigStore struct{ q PgxQuerier }

func NewProviderConfigStore(q PgxQuerier) *ProviderConfigStore {
	return &ProviderConfigStore{q: q}
}

func (s *ProviderConfigStore) ActivateProvider(ctx context.Context, key string) error {
	if s == nil || s.q == nil {
		return errors.New("AI provider repository is required")
	}
	if key == "" {
		return errors.New("provider key is required")
	}
	result, err := s.q.Exec(ctx, `UPDATE ai_providers SET enabled = true WHERE key = $1`, key)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return errors.New("provider is unavailable")
	}
	return nil
}

func (s *ProviderConfigStore) PublishPrice(ctx context.Context, capabilityID, providerID string, credits int64) error {
	if s == nil || s.q == nil {
		return errors.New("AI provider repository is required")
	}
	if capabilityID == "" || providerID == "" || credits < 0 {
		return errors.New("AI price fields are required")
	}
	_, err := s.q.Exec(ctx, `
		WITH closed AS (
			UPDATE ai_prices SET effective_to = now()
			WHERE capability_id = $1::uuid AND provider_id = $2::uuid AND effective_to IS NULL
		)
		INSERT INTO ai_prices (capability_id, provider_id, credits, effective_from)
		VALUES ($1::uuid, $2::uuid, $3, now())`, capabilityID, providerID, credits)
	return err
}
