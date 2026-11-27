package workspace

import (
	"context"
	"errors"
	"testing"

	"saasforge.local/backend/internal/kernel"
)

func TestRequireUnrestrictedRejectsOpaqueInvalidIDsBeforeQuery(t *testing.T) {
	if err := RequireUnrestricted(context.Background(), nil, "workspace"); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("invalid workspace id error = %v", err)
	}
}

func TestRolesAreDomainOwned(t *testing.T) {
	if RoleOwner == RoleMember || string(RoleAdmin) != "admin" {
		t.Fatal("workspace role constants are not stable")
	}
}
