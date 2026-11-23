package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
)

type AdminStore = facts.AdminStore
type AdminTransactions func(context.Context, identity.Session, string, func(AdminStore, string) error) error

func (s *Service) withAdmin(ctx context.Context, session identity.Session, permission string, fn func(AdminStore, string) error) error {
	if s == nil || s.admin == nil {
		return ErrUnavailable
	}
	return s.admin(ctx, session, permission, fn)
}
