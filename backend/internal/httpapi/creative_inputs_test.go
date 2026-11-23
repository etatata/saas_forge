package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestCreativeDraftRoutesUseMerchantAuthCSRFAndRevision(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, token, err := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "draft-http")
	if err != nil {
		t.Fatal(err)
	}
	w, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	catalogService, err := catalogstore.NewService(transactions, catalog.Config{})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, transactions.DB, "draft-http-fixture@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.PublishSkill(ctx, transactions.DB, actor, "marketing_video", "营销视频"); err != nil {
		t.Fatal(err)
	}
	inputService, err := creationstore.NewService(transactions, nil).WithInputConfig([]byte(strings.Repeat("T", 32)), creationstore.InputPorts(transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(catalogService), Skills: catalogstore.DraftSkillsQuery(catalogService)}))
	if err != nil {
		t.Fatal(err)
	}
	opts := BuildOptions{Transactions: transactions, Identity: auth, Catalog: catalogService, Creation: inputService}
	router := assembledMerchantRouter(t, opts)
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(handler http.Handler, method, path, body, origin, csrfHeader string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrfHeader)
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out
	}
	base := "/api/v1/workspaces/" + w.ID + "/creative-drafts/http-draft"
	body := `{"expectedRevision":"0","mode":"guided","content":{"prompt":"合成门店周末活动","skillVersionId":null,"attachments":[],"mentions":[],"preferences":{}}}`
	if out := call(router, "PUT", base, body, "https://merchant.test", "forged"); out.Code != 403 {
		t.Fatal("CSRF bypass", out.Code, out.Body.String())
	}
	out := call(router, "PUT", base, body, "https://merchant.test", csrf)
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	if out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("draft cache enabled")
	}
	var draft creation.InputDraft
	if err := json.Unmarshal(out.Body.Bytes(), &draft); err != nil || draft.Content.Prompt != "合成门店周末活动" || draft.Revision != "1" {
		t.Fatal(draft, err)
	}
	if out := call(router, "PUT", base, body, "https://merchant.test", csrf); out.Code != 409 {
		t.Fatal("stale save accepted", out.Code)
	}
	if out := call(router, "GET", base, "", "https://other.test", csrf); out.Code != 403 || strings.Contains(out.Body.String(), "合成门店") {
		t.Fatal("foreign origin read body", out.Code)
	}
	if out := call(assembledAdminRouter(t, opts), "GET", base, "", "https://admin.test", csrf); out.Code != 404 {
		t.Fatal("admin exposed drafts", out.Code)
	}
	out = call(router, "GET", base+"/summary?revision=1", "", "https://merchant.test", csrf)
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	var summary creation.InputSummary
	_ = json.Unmarshal(out.Body.Bytes(), &summary)
	if !summary.Skill.Defaulted || summary.Skill.Code != "marketing_video" || !summary.InputReady || summary.GenerationAllowed {
		t.Fatal("wrong summary", summary)
	}
	if out := call(router, "GET", base+"/summary", "", "https://merchant.test", csrf); out.Code != 400 {
		t.Fatal("missing required summary revision", out.Code)
	}
	out = call(router, "GET", "/api/v1/workspaces/"+w.ID+"/creative-drafts", "", "https://merchant.test", csrf)
	if out.Code != 200 || strings.Contains(out.Body.String(), "合成门店") {
		t.Fatal("list leaked body", out.Code, out.Body.String())
	}
	if out := call(assembledMerchantRouter(t, BuildOptions{Transactions: transactions, Identity: auth}), "GET", base, "", "https://merchant.test", csrf); out.Code != 503 {
		t.Fatal("missing private storage did not fail closed", out.Code)
	}
	if err := auth.Logout(ctx, identity.Merchant, token); err != nil {
		t.Fatal(err)
	}
	if out := call(router, "GET", base, "", "https://merchant.test", csrf); out.Code != 401 {
		t.Fatal("revoked session read draft", out.Code)
	}
}
