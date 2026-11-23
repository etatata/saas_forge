package httpapi

import (
	"context"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A foreign route must remain absent even if a caller forges trusted-site headers.
func TestAPIDomainRouteExposure(t *testing.T) {
	for _, path := range []string{"/api/v1/admin/auth/csrf", "/api/v1/admin/auth/session", "/api/v1/admin/workspaces", "/api/v1/admin/catalog/skills"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Origin", "https://admin.test")
		req.Header.Set("X-Identity-Domain", "admin")
		req.Header.Set("X-Forwarded-Host", "admin.test")
		w := httptest.NewRecorder()
		assembledMerchantRouter(t).ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("merchant API exposed %s: got %d, want 404", path, w.Code)
		}
		if strings.Contains(w.Body.String(), "SERVICE_UNAVAILABLE") {
			t.Error("foreign route reached domain middleware")
		}
	}
	for _, path := range []string{"/api/v1/auth/csrf", "/api/v1/auth/session", "/api/v1/workspaces", "/api/v1/auth/invitations/preview"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("X-Identity-Domain", "merchant")
		w := httptest.NewRecorder()
		assembledAdminRouter(t).ServeHTTP(w, req)
		if w.Code != 404 {
			t.Errorf("admin API exposed %s: got %d", path, w.Code)
		}
	}
}

// Separate identity instances must observe the same live revocation state.
func TestSplitAPIsObserveRevocationAndRejectCrossDomain(t *testing.T) {
	h := newAdminHarness(t)
	other, err := identity.New(identityinfra.Configure(h.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Now: func() time.Time { return *h.now }}))
	if err != nil {
		t.Fatal(err)
	}
	otherTransactions := identityinfra.Transactions{DB: h.db, Identity: other}

	merchant := assembledMerchantRouter(t, BuildOptions{Transactions: otherTransactions, Identity: other})
	admin := assembledAdminRouter(t, BuildOptions{Transactions: h.transactions, Identity: h.svc})
	token, workspace := h.merchant()
	manager := h.admin("split-manager@example.test", "merchant.read", "merchant.manage")
	h.router = merchant
	if w := h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+workspace.ID, token, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := h.call(identity.Merchant, "GET", "/api/v1/auth/session", manager.token, nil); w.Code != 401 {
		t.Fatal("admin session entered merchant API", w.Code)
	}
	h.router = admin
	if w := h.call(identity.Admin, "GET", "/api/v1/admin/workspaces", token, nil); w.Code != 401 {
		t.Fatal("merchant session entered admin API", w.Code)
	}
	if w := h.call(identity.Admin, "GET", "/api/v1/admin/workspaces", manager.token, nil, "Origin", "https://merchant.test"); w.Code != 403 {
		t.Fatal("foreign origin accepted", w.Code)
	}
	user, err := other.Authenticate(context.Background(), identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/admin/merchant-users/" + user.UserID + "/disable"
	body := []byte(`{"reason":"双 API 撤权验证"}`)
	if w := h.call(identity.Admin, "POST", path, manager.token, body); w.Code != 403 || errorCode(t, w) != "REAUTHENTICATION_REQUIRED" {
		t.Fatal("missing reauthentication", w.Code, w.Body.String())
	}
	h.stepUp(manager)
	if w := h.call(identity.Admin, "POST", path, manager.token, body, "X-CSRF-Token", "forged"); w.Code != 403 || errorCode(t, w) != "CSRF_REJECTED" {
		t.Fatal("forged CSRF accepted", w.Code)
	}
	if w := h.call(identity.Admin, "POST", path, manager.token, body); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	h.router = merchant
	if w := h.call(identity.Merchant, "GET", "/api/v1/auth/session", token, nil); w.Code != 401 {
		t.Fatal("separate merchant instance ignored revocation", w.Code)
	}
}

func TestUnconfiguredAPIsAreAliveButNotReady(t *testing.T) {
	for _, handler := range []http.Handler{assembledMerchantRouter(t), assembledAdminRouter(t)} {
		for path, want := range map[string]int{"/api/v1/health/live": 200, "/api/v1/health/ready": 503} {
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, httptest.NewRequest("GET", path, nil))
			if out.Code != want {
				t.Errorf("%s got %d want %d", path, out.Code, want)
			}
		}
	}
}
