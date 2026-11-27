package workspace

import (
	"context"
	"saasforge.local/backend/internal/kernel"
)

// Authorize rechecks private identity credentials after waiting for the workspace
// lock. Transaction ownership and construction of Access remain infrastructure.
func Authorize(ctx context.Context, actor kernel.Actor, access Access, authenticate func(context.Context, bool) error) error {
	if actor.Domain != kernel.Merchant {
		return kernel.ErrForbidden
	}
	if authenticate == nil || access == nil {
		return kernel.ErrInvalid
	}
	if err := authenticate(ctx, true); err != nil {
		return err
	}
	if _, _, err := NameAndRole(ctx, access, actor.UserID, actor.WorkspaceID, true); err != nil {
		return err
	}
	return authenticate(ctx, false)
}
