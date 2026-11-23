package catalogstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	catalogadminstore "dianying.local/backend/internal/catalog/store/admin"
	catalogmerchantstore "dianying.local/backend/internal/catalog/store/merchant"
	"dianying.local/backend/internal/identity"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"errors"
)

type WorkspaceTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}
type AdminTransactions interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}
type Transactions interface {
	WorkspaceTransactions
	AdminTransactions
}

// NewService 在装配层提供现有参数服务，不在 catalog 业务包反向导入适配器。
func NewService(auth Transactions, cfg catalog.Config) (*catalog.Service, error) {
	if auth == nil {
		return nil, errors.New("catalog requires identity")
	}
	if cfg.AdminTransactions == nil && auth != nil {
		cfg.AdminTransactions = func(ctx context.Context, session identity.Session, permission string, fn func(catalog.AdminStore, string) error) error {
			return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error { return fn(catalogadminstore.New(tx), actor) })
		}
	}
	if cfg.MerchantTransactions == nil {
		cfg.MerchantTransactions = func(ctx context.Context, session identity.Session, wid string, fn func(facts.MerchantStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(catalogmerchantstore.New(tx)) })
		}
	}
	if cfg.Parameters == nil {
		service, err := platformconfigstore.NewService(auth, cfg.Now)
		if err != nil {
			return nil, err
		}
		cfg.Parameters = service
	}
	return catalog.New(cfg)
}

func DraftSkillQuery(service *catalog.Service) func(context.Context, *sql.Tx, string) (catalog.DraftSkill, error) {
	return func(ctx context.Context, tx *sql.Tx, id string) (catalog.DraftSkill, error) {
		return service.DraftSkillTx(ctx, catalogreadmodel.New(tx), id)
	}
}
func DraftSkillsQuery(service *catalog.Service) func(context.Context, *sql.Tx) ([]catalog.DraftSkill, error) {
	return func(ctx context.Context, tx *sql.Tx) ([]catalog.DraftSkill, error) {
		return service.DraftSkillsTx(ctx, catalogreadmodel.New(tx))
	}
}
