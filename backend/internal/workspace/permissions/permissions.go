// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	MerchantRead   = "merchant.read"
	MerchantManage = "merchant.manage"
)

type Role string

const (
	Owner  Role = "owner"
	Admin  Role = "admin"
	Member Role = "member"
	Viewer Role = "viewer"
)

func ValidRole(role string) bool {
	return role == string(Owner) || role == string(Admin) || role == string(Member)
}

func CanGrantRole(actor, role string) bool {
	return ValidRole(role) && (actor == string(Owner) || (actor == string(Admin) && role == string(Member)))
}

func Allows(role Role, permission string) bool {
	switch role {
	case Owner:
		return true
	case Admin:
		return permission != "workspace.delete"
	case Member:
		return permission == "workspace.read" || permission == "ai.run"
	case Viewer:
		return permission == "workspace.read"
	default:
		return false
	}
}

func All() []string { return []string{MerchantRead, MerchantManage} }
