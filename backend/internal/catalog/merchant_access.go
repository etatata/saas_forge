package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
)

type MerchantTransactions func(context.Context, identity.Session, string, func(facts.MerchantStore) error) error

func (s *Service) withMerchant(ctx context.Context, session identity.Session, wid string, fn func(facts.MerchantStore) error) error {
	if s == nil || s.merchant == nil {
		return ErrUnavailable
	}
	return s.merchant(ctx, session, wid, fn)
}
