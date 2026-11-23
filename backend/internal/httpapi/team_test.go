package httpapi

import (
	"context"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"encoding/json"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHTTPTeamWritesAndPublicInvitePreviewUseCurrentAuthority(t *testing.T) {
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	mail := &registrationMail{}
	svc, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Sender: mail}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: svc}

	hash, _ := bcrypt.GenerateFromPassword([]byte("a-local-test-passphrase"), 12)
	id := identity.NewID()
	if _, err := db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'owner@example.test',$2,$3)", id, string(hash), time.Now()); err != nil {
		t.Fatal(err)
	}
	session, raw, err := svc.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "client")
	if err != nil {
		t.Fatal(err)
	}
	w, err := svc.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Reauthenticate(ctx, session, "a-local-test-passphrase", ""); err != nil {
		t.Fatal(err)
	}
	router := NewRouter(t, BuildOptions{Transactions: transactions, Identity: svc})
	csrf := svc.CSRFToken(identity.Merchant)
	call := func(method, path, body, token, key string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://merchant.test")
		r.Header.Set("X-CSRF-Token", token)
		r.Header.Set("Idempotency-Key", key)
		r.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		if auth {
			r.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: raw})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	prefix := "/api/v1/workspaces/" + w.ID
	if out := call("GET", prefix+"/members", "", "", "", false); out.Code != 401 {
		t.Fatal("team read accepted missing session", out.Code)
	}
	payload := `{"email":"team-new@example.test","role":"member"}`
	if out := call("POST", prefix+"/invitations", payload, "", "invite", true); out.Code != 403 {
		t.Fatal("team invite bypassed CSRF", out.Code)
	}
	out := call("POST", prefix+"/invitations", payload, csrf, "invite", true)
	if out.Code != 201 {
		t.Fatalf("invite=%d,%s", out.Code, out.Body.String())
	}
	var receipt identity.RegistrationInvitation
	if err := json.Unmarshal(out.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(mail.messages[0].Text)
	link, _ := url.Parse(words[len(words)-1])
	body, _ := json.Marshal(map[string]string{"token": link.Query().Get("token")})
	if out := call("POST", "/api/v1/auth/invitations/preview", string(body), csrf, "", false); out.Code != 200 {
		t.Fatal("public bearer preview unavailable", out.Code)
	}
	if out := call("POST", "/api/v1/auth/invitations/accept", string(body), csrf, "accept", false); out.Code != 401 {
		t.Fatal("invitation accepted without account session", out.Code)
	}
	if out := call("PATCH", prefix+"/members/"+session.UserID, `{"role":"member","expectedRevision":"0"}`, csrf, "", true); out.Code != 409 {
		t.Fatal("last owner boundary not mapped", out.Code)
	}
	if out := call("DELETE", prefix+"/invitations/"+receipt.ID, "", csrf, "", true); out.Code != 204 {
		t.Fatal("revocation failed", out.Code)
	}
	if out := call("POST", "/api/v1/auth/invitations/preview", string(body), csrf, "", false); out.Code != 400 {
		t.Fatal("revoked invite remained usable", out.Code)
	}
	if out := call("GET", prefix+"/members?limit=1", "", "", "", true); out.Code != 200 {
		t.Fatal("members list failed", out.Code)
	}
	memberID, adminID := identity.NewID(), identity.NewID()
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES
	 ($1,'fee-member@example.test',$3,now()),($2,'fee-admin@example.test',$3,now())`, memberID, adminID, string(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member'),($1,$3,'admin')`, w.ID, memberID, adminID); err != nil {
		t.Fatal(err)
	}
	feeURL := prefix + "/members/" + memberID + "/fee-limits"
	feeUpdate := `{"expectedRevision":"0","expectedMemberRevision":"0","single":"0","monthly":null,"reason":"合成测试"}`
	if before := call("GET", feeURL, "", "", "", true); before.Code != 200 || before.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(before.Body.String(), `"single":null`) {
		t.Fatal("owner could not read the default limit", before.Code, before.Body.String())
	}
	action := identity.NewID()
	if out := call("PUT", feeURL, feeUpdate, "", action, true); out.Code != 403 {
		t.Fatal("fee limit write bypassed CSRF", out.Code)
	}
	adminSession, adminRaw, err := svc.Login(ctx, identity.Merchant, "fee-admin@example.test", "a-local-test-passphrase", "", "fee-admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Reauthenticate(ctx, adminSession, "a-local-test-passphrase", ""); err != nil {
		t.Fatal(err)
	}
	ownerRaw := raw
	raw = adminRaw
	if out := call("GET", feeURL, "", "", "", true); out.Code != 403 {
		t.Fatal("administrator could read owner-only settings", out.Code)
	}
	if out := call("PUT", feeURL, feeUpdate, csrf, action, true); out.Code != 403 {
		t.Fatal("administrator could set a member fee limit", out.Code)
	}
	raw = ownerRaw
	first := call("PUT", feeURL, feeUpdate, csrf, action, true)
	if first.Code != 200 || !strings.Contains(first.Body.String(), `"single":"0"`) || !strings.Contains(first.Body.String(), `"revision":"1"`) {
		t.Fatal("owner fee limit write failed", first.Code, first.Body.String())
	}
	if replay := call("PUT", feeURL, feeUpdate, csrf, action, true); replay.Code != 200 || replay.Body.String() != first.Body.String() {
		t.Fatal("the same action did not return the same setting receipt", replay.Code, replay.Body.String())
	}
}
