package identity

import (
	assetsperms "dianying.local/backend/internal/assets/permissions"
	catalogperms "dianying.local/backend/internal/catalog/permissions"
	platformconfigperms "dianying.local/backend/internal/platformconfig/permissions"

	"context"
)

const (
	PermissionContentRead        = assetsperms.ContentRead
	PermissionContentConfigure   = assetsperms.ContentConfigure
	PermissionContentPublish     = assetsperms.ContentPublish
	PermissionCatalogRead        = catalogperms.CatalogRead
	PermissionCatalogConfigure   = catalogperms.CatalogConfigure
	PermissionSkillPublish       = catalogperms.SkillPublish
	PermissionOperationRead      = platformconfigperms.OperationRead
	PermissionOperationConfigure = platformconfigperms.OperationConfigure
	PermissionFinanceConfigure   = platformconfigperms.FinanceConfigure
)

// CheckAdminPermission checks current credentials for read-only operations.
// Mutating callers must use infrastructure's authorized transaction instead.
func (s *Service) CheckAdminPermission(ctx context.Context, session Session, permission string) (string, error) {
	var actor string
	err := s.transact(ctx, func(tx Store) error {
		u, err := s.Bind(tx).VerifyAdmin(ctx, session, permission)
		actor = u.ID
		return err
	})
	return actor, err
}
func AdminAudit(ctx context.Context, store Store, actorID, targetID, action string, details map[string]any) error {
	return consoleAudit(ctx, store, actorID, targetID, "", action, details)
}
