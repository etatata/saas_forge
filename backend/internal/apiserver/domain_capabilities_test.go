package apiserver

import (
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	"dianying.local/backend/internal/workspace"
	"github.com/gin-gonic/gin"
)

type parameterCapability struct{ platformconfig.Operations }

func TestBuildersPreserveExplicitDomainCapabilities(t *testing.T) {
	parameters := &parameterCapability{}
	space := &workspace.Service{}
	want := identity.Session{IdentityDomain: identity.Merchant, UserID: "bound-merchant"}
	calls := 0
	factory := func(session identity.Session) *workspace.Service {
		calls++
		if session.UserID != want.UserID || session.IdentityDomain != want.IdentityDomain {
			t.Fatal("workspace factory received a different identity")
		}
		return space
	}
	in := BuildOptions{Identity: &identity.Service{}, Transactions: assemblyTransactions{}, Parameters: parameters, Workspaces: factory}
	admin, err := BuildAdminDependencies(in)
	if err != nil || admin.Parameters != parameters {
		t.Fatalf("explicit parameter capability replaced: %v", err)
	}
	merchant, err := BuildMerchantDependencies(in)
	if err != nil || merchant.Workspaces == nil {
		t.Fatalf("missing workspace capability: %v", err)
	}
	if calls != 0 || merchant.Workspaces(want) != space || calls != 1 {
		t.Fatal("workspace factory was invoked eagerly or replaced")
	}
}

func TestParametersRoutesDoNotRequireCatalogFacade(t *testing.T) {
	router := NewAdminRouter(Options{Parameters: &parameterCapability{}}).(*gin.Engine)
	for _, route := range router.Routes() {
		if route.Method == "GET" && route.Path == "/api/v1/admin/operations/parameters" {
			return
		}
	}
	t.Fatal("explicit parameter operations lost their route without catalog")
}

func TestBuildersRejectDomainCapabilitiesWithoutAuthorization(t *testing.T) {
	for _, in := range []BuildOptions{
		{Parameters: &parameterCapability{}},
		{Workspaces: func(identity.Session) *workspace.Service { return nil }},
	} {
		for _, build := range []func(BuildOptions) (Options, error){BuildMerchantDependencies, BuildAdminDependencies} {
			if _, err := build(in); err == nil {
				t.Fatal("domain capability accepted without identity and transactions")
			}
		}
	}
}
