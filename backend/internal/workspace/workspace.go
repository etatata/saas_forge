// Package workspace owns merchant-space membership and restriction gates.
// Authentication and admin policy remain in identity; this package accepts
// only an already opened query boundary and never trusts client claims.
package workspace

import (
	"context"

	"errors"

	"saasforge.local/backend/internal/kernel"
	perms "saasforge.local/backend/internal/workspace/permissions"
)

type Role = perms.Role

const (
	RoleOwner  = perms.Owner
	RoleAdmin  = perms.Admin
	RoleMember = perms.Member
)

type Member struct {
	UserID      string
	WorkspaceID string
	Role        Role
}

var (
	ErrNotFound            = kernel.ErrNotFound
	ErrWorkspaceRestricted = errors.New("workspace restricted")
	ErrLastOwner           = errors.New("last owner required")
)

func RequireUnrestricted(ctx context.Context, q Access, workspaceID string) error {
	if !validID(workspaceID) {
		return ErrNotFound
	}
	var restricted bool
	err := q.Restriction(ctx, workspaceID, &restricted)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if restricted {
		return ErrWorkspaceRestricted
	}
	return nil
}

func validID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if (i == 8 || i == 13 || i == 18 || i == 23) && c == '-' {
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
