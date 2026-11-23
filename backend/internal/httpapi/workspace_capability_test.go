package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workspace"
)

func TestWorkspaceHTTPRequiresExplicitCapabilityBoundToCurrentSession(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	session, token, err := auth.Login(context.Background(), identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "workspace-capability")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		factory func(identity.Session) *workspace.Service
		want    int
	}{
		{"owner", auth.WorkspaceService, 200},
		{"missing", nil, 503},
		{"nil result", func(identity.Session) *workspace.Service { return nil }, 503},
		{"different session", func(s identity.Session) *workspace.Service {
			s.UserID = kernel.NewID()
			return auth.WorkspaceService(s)
		}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options, err := apiserver.BuildMerchantDependencies(apiserver.BuildOptions{Identity: auth, Transactions: transactions})
			if err != nil {
				t.Fatal(err)
			}
			options.Workspaces = tc.factory
			router := NewMerchantRouter(options)
			req := httptest.NewRequest("GET", "/api/v1/workspaces", nil)
			req.Header.Set("Origin", "https://merchant.test")
			req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			if out.Code != tc.want {
				t.Fatalf("actor=%s status=%d want=%d body=%s", session.IdentityDomain, out.Code, tc.want, out.Body.String())
			}
		})
	}
}
