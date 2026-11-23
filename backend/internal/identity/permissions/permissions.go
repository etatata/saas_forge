// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	AdminManage = "admin.manage"
)

func All() []string { return []string{AdminManage} }
