// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	MerchantRead   = "merchant.read"
	MerchantManage = "merchant.manage"
)

func All() []string { return []string{MerchantRead, MerchantManage} }
