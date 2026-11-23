package httpapi

import (
	"bytes"
	"context"
	"database/sql"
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

func TestMarketingRequestHTTPAdmitsOnceWithoutChargingOrQueuing(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, token, err := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "marketing-http")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, transactions.DB, "marketing-http@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = catalogtest.PublishSkill(ctx, transactions.DB, actor, "marketing_video", "营销视频"); err != nil {
		t.Fatal(err)
	}
	category, err := catalogstore.NewService(transactions, catalog.Config{})
	if err != nil {
		t.Fatal(err)
	}
	create, err := creationstore.NewService(transactions, nil).WithInputConfig([]byte(strings.Repeat("M", 32)), creationstore.InputPorts(transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(category)}))
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err = transactions.WithWorkspaceTx(ctx, session, space.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), space.ID, session.UserID, "合成营销请求", "marketing-http-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft, err := create.SaveInput(ctx, session, space.ID, "marketing-http", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成商品展示", Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{}}})
	if err != nil {
		t.Fatal(err)
	}
	options := BuildOptions{Transactions: transactions, Identity: auth, Catalog: category, Creation: create}
	router := assembledMerchantRouter(t, options)
	path := "/api/v1/workspaces/" + space.ID + "/projects/" + project + "/marketing-requests"
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(handler http.Handler, target, key, body, origin, header string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, target, bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		request.Header.Set("X-CSRF-Token", header)
		request.Header.Set("Idempotency-Key", key)
		request.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		request.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	body := `{"licenseRegion":"CN","draftId":"marketing-http","revision":"1"}`
	if response := call(router, path, "send", body, "https://merchant.test", "forged"); response.Code != 403 {
		t.Fatal("CSRF bypass", response.Code, response.Body.String())
	}
	response := call(router, path, "send", body, "https://merchant.test", csrf)
	if response.Code != 202 {
		t.Fatal("marketing request not admitted", response.Code, response.Body.String())
	}
	var admitted creation.Admission
	if err = json.Unmarshal(response.Body.Bytes(), &admitted); err != nil || admitted.VideoTaskID == "" || admitted.Status != "awaiting_confirmation" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(admitted, err)
	}
	if strings.Contains(response.Body.String(), "合成商品展示") {
		t.Fatal("private input leaked into receipt")
	}
	if _, err = create.SaveInput(ctx, session, space.ID, draft.ID, creation.InputWrite{ExpectedRevision: "1", Mode: "guided", Content: creation.InputContent{Prompt: "修改后的合成商品", Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{}}}); err != nil {
		t.Fatal(err)
	}
	replay := call(router, path, "send", body, "https://merchant.test", csrf)
	var original creation.Admission
	if err = json.Unmarshal(replay.Body.Bytes(), &original); err != nil || replay.Code != 202 || original.VideoTaskID != admitted.VideoTaskID {
		t.Fatal("retry did not restore original request", replay.Code, original, err)
	}
	for _, attempt := range []struct{ target, key, body string }{
		{path, "new-stale", body},
		{path, "send", `{"licenseRegion":"CN","draftId":"marketing-http","revision":"2"}`},
		{path, "", body},
		{path, "forged-fee", `{"licenseRegion":"CN","draftId":"marketing-http","revision":"2","maxCredits":1}`},
		{path, "batch", `{"licenseRegion":"CN","draftId":"marketing-http","revision":"2","batch":true}`},
		{strings.Replace(path, project, identity.NewID(), 1), "other-project", body},
		{strings.Replace(path, space.ID, identity.NewID(), 1), "other-space", body},
	} {
		if response := call(router, attempt.target, attempt.key, attempt.body, "https://merchant.test", csrf); response.Code < 400 || response.Code >= 500 {
			t.Fatal("invalid request not rejected", attempt.key, response.Code, response.Body.String())
		}
	}
	if response := call(assembledAdminRouter(t, options), path, "admin", body, "https://admin.test", csrf); response.Code != 404 {
		t.Fatal("admin exposes merchant request", response.Code)
	}
	if _, err = transactions.DB.Exec(`UPDATE workspaces SET restricted_at=now(),restriction_reason='synthetic request restriction',restricted_by=$1 WHERE id=$2`, actor, space.ID); err != nil {
		t.Fatal(err)
	}
	if response := call(router, path, "restricted", `{"licenseRegion":"CN","draftId":"marketing-http","revision":"2"}`, "https://merchant.test", csrf); response.Code != 403 {
		t.Fatal("restricted workspace admitted new request", response.Code, response.Body.String())
	}
	if _, err = transactions.DB.Exec(`UPDATE workspaces SET restricted_at=NULL,restriction_reason=NULL,restricted_by=NULL WHERE id=$1`, space.ID); err != nil {
		t.Fatal(err)
	}
	if err = transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE merchant_users SET default_workspace_id=NULL WHERE id=$1`, session.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, space.ID, session.UserID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if response := call(router, path, "send", body, "https://merchant.test", csrf); response.Code != 403 && response.Code != 404 {
		t.Fatal("revoked member restored private receipt", response.Code, response.Body.String())
	}
	var requests, tasks, units, runs, jobs, events int
	if err = transactions.DB.QueryRow(`SELECT (SELECT count(*) FROM creation_requests),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM billing_units),(SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM creation_task_events WHERE kind='admitted')`).Scan(&requests, &tasks, &units, &runs, &jobs, &events); err != nil {
		t.Fatal(err)
	}
	if requests != 1 || tasks != 1 || events != 1 || units != 0 || runs != 0 || jobs != 0 {
		t.Fatal("sending duplicated work or charged/queued before confirmation", requests, tasks, events, units, runs, jobs)
	}
}
