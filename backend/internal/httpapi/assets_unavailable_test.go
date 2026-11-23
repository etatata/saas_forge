package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestAssetRoutesRemainRegisteredWithoutStorage(t *testing.T) {
	router := assembledMerchantRouter(t)
	for _, path := range []string{"asset-profiles?kind=product", "projects", "characters", "system-assets", "explore/templates"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/workspaces/space/"+path, nil))
		if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVICE_UNAVAILABLE") {
			t.Fatalf("%s: want configured route reaching identity availability check, got %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestAssetRoutesReturnUnavailableAfterAuthentication(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	session, token, err := auth.Login(context.Background(), identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "asset-unavailable")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(context.Background(), kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	router := assembledMerchantRouter(t, BuildOptions{Transactions: transactions, Identity: auth})
	for _, path := range []string{"asset-profiles?kind=product", "projects", "characters", "system-assets", "explore/templates"} {
		for _, loggedIn := range []bool{false, true} {
			req := httptest.NewRequest("GET", "/api/v1/workspaces/"+space.ID+"/"+path, nil)
			req.Header.Set("Origin", "https://merchant.test")
			if loggedIn {
				req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			want, code := 401, "UNAUTHENTICATED"
			if loggedIn {
				want, code = 503, "ASSET_VALIDATION_UNAVAILABLE"
			}
			if w.Code != want || !strings.Contains(w.Body.String(), code) {
				t.Fatalf("%s authenticated=%v: %d %s", path, loggedIn, w.Code, w.Body.String())
			}
		}
	}
}
