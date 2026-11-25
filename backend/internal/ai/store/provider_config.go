package aistore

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
