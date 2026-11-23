// Package httpapi preserves the prior factory API while apiserver owns assembly.
// Concrete controllers live in merchant/admin/callbacks; this package has no routes.
package httpapi

import (
	"dianying.local/backend/internal/apiserver"
	"net/http"
)

type Options = apiserver.Options

func NewMerchantRouter(options ...Options) http.Handler {
	return apiserver.NewMerchantRouter(options...)
}
func NewAdminRouter(options ...Options) http.Handler { return apiserver.NewAdminRouter(options...) }
