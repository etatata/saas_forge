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

func TestHTTPWorkspacesRequireMerchantSessionOriginCSRFAndIdempotency(t *testing.T) {
	router, svc := authRouter(t)
	ctx := context.Background()
	_, raw, err := svc.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	csrf := svc.CSRFToken(identity.Merchant)
	call := func(method, path, body, origin, token, key string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", token)
		req.Header.Set("Idempotency-Key", key)
		if authenticated {
			req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: raw})
		}
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if w := call("GET", "/api/v1/workspaces", "", "https://merchant.test", "", "", false); w.Code != 401 {
		t.Fatal("read accepted missing session", w.Code)
	}
	if w := call("POST", "/api/v1/workspaces/ensure", "{}", "https://attacker.test", csrf, "", true); w.Code != 403 {
		t.Fatal("untrusted origin accepted", w.Code)
	}
	if w := call("POST", "/api/v1/workspaces/ensure", "{}", "https://merchant.test", "", "", true); w.Code != 403 {
		t.Fatal("write bypassed CSRF", w.Code)
	}
	w := call("POST", "/api/v1/workspaces/ensure", "{}", "https://merchant.test", csrf, "", true)
	if w.Code != 200 {
		t.Fatalf("default=%d,%s", w.Code, w.Body.String())
	}
	var def identity.Workspace
	if err := json.Unmarshal(w.Body.Bytes(), &def); err != nil {
		t.Fatal(err)
	}
	if w := call("POST", "/api/v1/workspaces", `{"name":"新增空间"}`, "https://merchant.test", csrf, "", true); w.Code != 400 {
		t.Fatal("create omitted idempotency key", w.Code)
	}
	w = call("POST", "/api/v1/workspaces", `{"name":"新增空间"}`, "https://merchant.test", csrf, "same", true)
	if w.Code != 201 {
		t.Fatalf("create=%d,%s", w.Code, w.Body.String())
	}
	first := w.Body.String()
	w = call("POST", "/api/v1/workspaces", `{"name":"新增空间"}`, "https://merchant.test", csrf, "same", true)
	if w.Code != 201 || w.Body.String() != first {
		t.Fatal("HTTP retry changed receipt", w.Code)
	}
	if w := call("POST", "/api/v1/workspaces", `{"name":"different"}`, "https://merchant.test", csrf, "same", true); w.Code != 409 {
		t.Fatal("payload conflict not mapped", w.Code)
	}
	if w := call("GET", "/api/v1/workspaces/"+identity.NewID(), "", "https://merchant.test", "", "", true); w.Code != 404 {
		t.Fatal("foreign space not hidden", w.Code)
	}
	w = call("PATCH", "/api/v1/workspaces/"+def.ID, `{"name":"已更新","expectedRevision":"0"}`, "https://merchant.test", csrf, "", true)
	if w.Code != 200 {
		t.Fatal("rename failed", w.Code, w.Body.String())
	}
	if err := svc.Logout(ctx, identity.Merchant, raw); err != nil {
		t.Fatal(err)
	}
	if w := call("GET", "/api/v1/workspaces/"+def.ID, "", "https://merchant.test", "", "", true); w.Code != 401 {
		t.Fatal("old session read workspace", w.Code)
	}
}
