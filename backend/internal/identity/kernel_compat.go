package identity

import (
	"context"
	"errors"

	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
)

// Compatibility aliases keep existing session callers source-compatible while
// new domain code imports kernel/workspace directly. They are not a second
// error or ID implementation.
type Domain = kernel.Domain

const (
	Merchant = kernel.Merchant
	Admin    = kernel.Admin
)

var (
	ErrUnauthenticated     = kernel.ErrUnauthenticated
	ErrForbidden           = kernel.ErrForbidden
	ErrNotFound            = kernel.ErrNotFound
	ErrConflict            = kernel.ErrConflict
	ErrLastOwner           = workspace.ErrLastOwner
	ErrReauthentication    = errors.New("reauthentication required")
	ErrInvalid             = kernel.ErrInvalid
	ErrRateLimited         = kernel.ErrRateLimited
	ErrEmailUnverified     = errors.New("email verification required")
	ErrDelivery            = errors.New("email delivery unavailable")
	ErrWorkspaceRestricted = workspace.ErrWorkspaceRestricted
	ErrLastAdminManager    = errors.New("last admin manager required")
	ErrSelfChange          = errors.New("admin cannot change own account")
)

func NewID() string { return kernel.NewID() }

// RequireWorkspaceUnrestricted remains as a compatibility entry point for
// existing identity tests and callers; ownership of the gate is workspace.
func RequireWorkspaceUnrestricted(ctx context.Context, q workspace.Access, workspaceID string) error {
	return workspace.RequireUnrestricted(ctx, q, workspaceID)
}
