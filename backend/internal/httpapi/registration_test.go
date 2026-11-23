package httpapi

import (
	"context"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/testutil"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type registrationMail struct{ messages []identity.Message }

func (m *registrationMail) Send(_ context.Context, message identity.Message) error {
	m.messages = append(m.messages, message)
	return nil
}
func TestHTTPInvitedRegistrationUsesTrustedMerchantBoundary(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	mail := &registrationMail{}
	svc, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", OperatorRef: "test:operator", Sender: mail}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: svc}

	if _, err := svc.IssueRegistrationInvite(ctx, "new@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(mail.messages[0].Text)
	link, err := url.Parse(words[len(words)-1])
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"email": "new@example.test", "password": "a-local-test-passphrase", "token": link.Query().Get("token")})
	csrf := svc.CSRFToken(identity.Merchant)
	router := NewRouter(t, BuildOptions{Transactions: transactions, Identity: svc})
	call := func(path, origin, header, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(string(payload)))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", header)
		req.Header.Set("Idempotency-Key", key)
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if w := call("/api/v1/auth/register", "https://attacker.test", csrf, "key"); w.Code != 403 {
		t.Fatal("register accepted foreign origin", w.Code)
	}
	if w := call("/api/v1/auth/register", "https://merchant.test", "", "key"); w.Code != 403 {
		t.Fatal("register bypassed CSRF", w.Code)
	}
	if w := call("/api/v1/auth/register", "https://merchant.test", csrf, ""); w.Code != 400 {
		t.Fatal("registration omitted idempotency key", w.Code)
	}
	w := call("/api/v1/auth/register", "https://merchant.test", csrf, "key")
	if w.Code != 201 {
		t.Fatalf("register=%d,%s", w.Code, w.Body.String())
	}
	first := w.Body.String()
	if w := call("/api/v1/auth/register", "https://merchant.test", csrf, "key"); w.Code != 201 || w.Body.String() != first {
		t.Fatal("HTTP recovery did not return original attribution", w.Code)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("registration unexpectedly issued session")
	}
	if w := call("/api/v1/admin/auth/register", "https://admin.test", csrf, "key"); w.Code != 404 {
		t.Fatal("public admin registration exposed", w.Code)
	}
	if w := call("/api/v1/auth/registration-invitations", "https://merchant.test", csrf, "key"); w.Code != 404 {
		t.Fatal("public invitation issuance exposed", w.Code)
	}
}
