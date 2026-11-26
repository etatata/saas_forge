package workspace

import perms "saasforge.local/backend/internal/workspace/permissions"

// ValidRole validates the merchant workspace role, never a platform admin role.
func ValidRole(role string) bool {
	return perms.ValidRole(role)
}

// CanGrantRole is shared by invitation issuance and role changes. The caller
// reads the current actor membership inside the same transaction as the write.
func CanGrantRole(actor, role string) bool {
	return perms.CanGrantRole(actor, role)
}
