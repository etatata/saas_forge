package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"dianying.local/backend/internal/apiserver"
)

type BuildOptions = apiserver.BuildOptions

func assembledMerchantRouter(t *testing.T, options ...BuildOptions) http.Handler {
	t.Helper()
	var in BuildOptions
	if len(options) > 0 {
		in = options[0]
	}
	out, err := apiserver.BuildMerchantDependencies(in)
	if err != nil {
		t.Fatal(err)
	}
	return validateContractResponses(t, NewMerchantRouter(out), "merchant")
}

func assembledAdminRouter(t *testing.T, options ...BuildOptions) http.Handler {
	t.Helper()
	var in BuildOptions
	if len(options) > 0 {
		in = options[0]
	}
	out, err := apiserver.BuildAdminDependencies(in)
	if err != nil {
		t.Fatal(err)
	}
	return validateContractResponses(t, NewAdminRouter(out), "admin")
}

// Existing cross-domain regression cases run against the two production routers.
// This dispatcher exists only in tests; no production command exposes a mixed router.
func NewRouter(t *testing.T, options ...BuildOptions) http.Handler {
	t.Helper()
	merchant, admin := assembledMerchantRouter(t, options...), assembledAdminRouter(t, options...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/admin" || strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
			admin.ServeHTTP(w, r)
		} else {
			merchant.ServeHTTP(w, r)
		}
	})
}
