package workspace

// ValidRole validates the merchant workspace role, never a platform admin role.
func ValidRole(role string) bool {
	return role == string(RoleOwner) || role == string(RoleAdmin) || role == string(RoleMember)
}

// CanGrantRole is shared by invitation issuance and role changes. The caller
// reads the current actor membership inside the same transaction as the write.
func CanGrantRole(actor, role string) bool {
	return ValidRole(role) && (actor == string(RoleOwner) || (actor == string(RoleAdmin) && role == string(RoleMember)))
}
