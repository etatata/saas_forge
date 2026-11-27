package identity

import (
	"context"
)

const (
	PermissionContentRead             = "content.read"
	PermissionContentConfigure        = "content.configure"
	PermissionContentPublish          = "content.publish"
	PermissionCatalogRead             = "catalog.read"
	PermissionCatalogConfigure        = "catalog.configure"
	PermissionSkillPublish            = "skill.publish"
	PermissionOperationRead           = "operation.read"
	PermissionOperationConfigure      = "operation.configure"
	PermissionFinanceConfigure        = "finance.configure"
	PermissionPlatformConfigRead      = "platform-config.read"
	PermissionPlatformConfigConfigure = "platform-config.configure"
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
