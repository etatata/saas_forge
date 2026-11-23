package httpapi

import (
	"context"
	"dianying.local/backend/internal/accesspolicy"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

func authRouter(t *testing.T) (http.Handler, *identity.Service) {
	router, core, _ := authRouterWithTransactions(t)
	return router, core
}
func authRouterWithTransactions(t *testing.T) (http.Handler, *identity.Service, identityinfra.Transactions) {
	t.Helper()
	db := testutil.MigratedDatabase(t)
	svc, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"}))
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("a-local-test-passphrase"), 12)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,$2,$3,$4)", identity.NewID(), "owner@example.test", string(hash), time.Now()); err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: svc}
	return NewRouter(t, BuildOptions{Identity: svc, Transactions: transactions}), svc, transactions
}

func TestHTTPLoginCSRFDomainAndLogout(t *testing.T) {
	router, svc := authRouter(t)
	call := func(method, path, origin, body string, cookies []*http.Cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("X-Identity-Domain", "admin")
		req.Header.Set("X-Forwarded-Host", "admin.test")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if w := call("GET", "/api/v1/auth/csrf", "https://attacker.test", "", nil, ""); w.Code != 403 {
		t.Fatalf("untrusted origin status=%d", w.Code)
	}
	w := call("GET", "/api/v1/auth/csrf", "https://merchant.test", "", nil, "")
	if w.Code != 200 {
		t.Fatalf("CSRF status=%d, want 200", w.Code)
	}
	var csrf struct {
		Token string `json:"csrfToken"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &csrf); err != nil {
		t.Fatal(err)
	}
	csrfCookies := w.Result().Cookies()
	payload := `{"email":"owner@example.test","password":"a-local-test-passphrase"}`
	for _, origin := range []string{"", "https://attacker.test"} {
		if got := call("POST", "/api/v1/auth/login", origin, payload, csrfCookies, csrf.Token); got.Code != 403 {
			t.Fatal("login accepted wrong origin")
		}
	}
	if got := call("POST", "/api/v1/auth/login", "https://merchant.test", payload, csrfCookies, ""); got.Code != 403 {
		t.Fatal("login accepted missing CSRF")
	}
	w = call("POST", "/api/v1/auth/login", "https://merchant.test", payload, csrfCookies, csrf.Token)
	if w.Code != 200 {
		t.Fatalf("login=%d: %s", w.Code, w.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == identity.CookieName(identity.Merchant) {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("session Cookie not issued")
	}
	if !sessionCookie.Secure || !sessionCookie.HttpOnly || sessionCookie.Domain != "" || sessionCookie.Path != "/" || sessionCookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("unsafe session cookie attributes")
	}
	if _, err := svc.Authenticate(context.Background(), identity.Merchant, sessionCookie.Value); err != nil {
		t.Fatal(err)
	}
	cookies := append(csrfCookies, sessionCookie)
	if got := call("GET", "/api/v1/admin/auth/session", "https://admin.test", "", cookies, ""); got.Code != 401 {
		t.Fatal("merchant token entered admin")
	}
	if got := call("GET", "/api/v1/auth/session", "https://merchant.test", "", cookies, ""); got.Code != 200 {
		t.Fatalf("valid session status=%d", got.Code)
	}
	if got := call("POST", "/api/v1/auth/logout", "https://merchant.test", "{}", cookies, csrf.Token); got.Code != 204 {
		t.Fatalf("logout status=%d", got.Code)
	}
	if got := call("GET", "/api/v1/auth/session", "https://merchant.test", "", cookies, ""); got.Code != 401 {
		t.Fatal("old Cookie remained valid after logout")
	}
}

func TestCSRFTokensAreDomainBoundAndCannotBeForged(t *testing.T) {
	_, svc := authRouter(t)
	token := svc.CSRFToken(identity.Merchant)
	if !svc.ValidCSRF(identity.Merchant, token) {
		t.Fatal("new CSRF rejected")
	}
	if svc.ValidCSRF(identity.Admin, token) {
		t.Fatal("CSRF crossed identity domain")
	}
	if svc.ValidCSRF(identity.Merchant, token+"x") {
		t.Fatal("forged CSRF accepted")
	}
}

func TestRecoveryEndpointsRequireCSRFAndHideAccountExistence(t *testing.T) {
	router, svc := authRouter(t)
	for _, prefix := range []string{"/api/v1/auth", "/api/v1/admin/auth"} {
		domain := identity.Merchant
		origin := "https://merchant.test"
		if strings.Contains(prefix, "admin") {
			domain = identity.Admin
			origin = "https://admin.test"
		}
		token := svc.CSRFToken(domain)
		for _, email := range []string{"owner@example.test", "absent@example.test"} {
			req := httptest.NewRequest("POST", prefix+"/email/request", strings.NewReader(`{"email":"`+email+`","purpose":"reset_password"}`))
			req.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 403 {
				t.Fatal("email request did not enforce CSRF")
			}
			req = httptest.NewRequest("POST", prefix+"/email/request", strings.NewReader(`{"email":"`+email+`","purpose":"reset_password"}`))
			req.Header.Set("Origin", origin)
			req.Header.Set("X-CSRF-Token", token)
			req.AddCookie(&http.Cookie{Name: identity.CSRFName(domain), Value: token})
			w = httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 503 {
				t.Fatalf("unconfigured mail response differed: %d", w.Code)
			}
		}
	}
}
