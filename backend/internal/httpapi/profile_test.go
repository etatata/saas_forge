package httpapi

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPPersonalProfileUsesCurrentMerchantSessionAndStrictWrites(t *testing.T) {
	router, s := authRouter(t)
	ctx := context.Background()
	_, raw, err := s.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "profile-client")
	if err != nil {
		t.Fatal(err)
	}
	csrf := s.CSRFToken(identity.Merchant)
	call := func(method, path, body, origin, token string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", token)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		if auth {
			r.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: raw})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	path := "/api/v1/auth/profile"
	if out := call("GET", path, "", "https://merchant.test", "", false); out.Code != 401 {
		t.Fatal("profile accepted no session", out.Code)
	}
	if out := call("GET", path, "", "https://evil.test", "", true); out.Code != 403 {
		t.Fatal("profile crossed origin", out.Code)
	}
	out := call("GET", path, "", "https://merchant.test", "", true)
	if out.Code != 200 {
		t.Fatal("profile read unavailable", out.Code)
	}
	var p identity.Profile
	if err = json.Unmarshal(out.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	body := `{"nickname":"merchant","uiLocale":"zh-CN","expectedRevision":"` + p.Revision + `"}`
	if out = call("PATCH", path, body, "https://merchant.test", "", true); out.Code != 403 {
		t.Fatal("profile bypassed CSRF", out.Code)
	}
	if out = call("PATCH", path, body, "https://merchant.test", csrf, true); out.Code != 200 {
		t.Fatal("profile update failed", out.Code, out.Body.String())
	}
	if out = call("PATCH", path, body, "https://merchant.test", csrf, true); out.Code != 409 {
		t.Fatal("profile conflict not preserved", out.Code)
	}
	if out = call("PATCH", path, `{"userId":"another","nickname":"bad","uiLocale":"zh-CN","expectedRevision":"1"}`, "https://merchant.test", csrf, true); out.Code != 400 {
		t.Fatal("profile accepted client-selected identity", out.Code)
	}
	if out = call("GET", "/api/v1/admin/auth/profile", "", "https://admin.test", "", true); out.Code != 404 {
		t.Fatal("merchant profile added in admin domain", out.Code)
	}
	if err = s.Logout(ctx, identity.Merchant, raw); err != nil {
		t.Fatal(err)
	}
	if out = call("GET", path, "", "https://merchant.test", "", true); out.Code != 401 {
		t.Fatal("old session read profile", out.Code)
	}
}
