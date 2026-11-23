package httpapi

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

type marketingConfirmationHTTPFixture struct {
	h                    *adminHarness
	token, project, path string
	workspace            identity.Workspace
	session              identity.Session
	admin                consoleAdmin
	create               *creation.Service
	options              BuildOptions
	admitted             creation.Admission
}

func marketingConfirmationFixture(t *testing.T, profiles ...catalog.ProductionProfile) marketingConfirmationHTTPFixture {
	h := newAdminHarness(t)
	ctx := context.Background()
	token, w := h.merchant()
	session, err := h.svc.Authenticate(ctx, identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	admin := h.admin("plan-publisher@example.test", "catalog.read", "catalog.configure", "skill.publish")
	tiers := map[string]catalogtest.ChainIDs{}
	for _, item := range []struct{ stage, code, unit string }{{"script", "script.generate", "request"}, {"keyframe", "image.generate", "image"}, {"video", "video.image_to_video", "second"}} {
		spec := json.RawMessage(`{}`)
		if item.stage == "keyframe" {
			spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		tiers[item.stage], err = catalogtest.Publish(ctx, h.db, admin.session.UserID, catalogtest.Chain{Capability: item.code, CapabilitySpec: catalogtest.ExecutionSpec(item.code), TierSpec: spec, Unit: item.unit, CapabilityPublished: true, Route: true, Price: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	workflow := "marketing_video"
	draft := catalog.SkillDraft{Workflow: &workflow, Capabilities: []string{"script.generate", "image.generate", "video.image_to_video"}, Display: map[string]catalog.SkillDisplay{"zh-CN": {Name: "营销视频", Description: "合成测试"}}, Inputs: []catalog.SkillInput{{Key: "prompt", Kind: "text", Required: true, Labels: map[string]string{"zh-CN": "创作输入"}}}, Confirmations: []catalog.SkillConfirmation{{Key: "script", Labels: map[string]string{"zh-CN": "确认"}}}, MarketingPlan: &catalog.MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: tiers["script"].TierID, KeyframeTierID: tiers["keyframe"].TierID, VideoTierID: tiers["video"].TierID}}
	draft.ProductionProfiles = profiles
	body, _ := json.Marshal(map[string]any{"code": "marketing_video", "draft": draft})
	created := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills", admin.token, body)
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body.String())
	}
	var detail catalog.SkillDetail
	_ = json.Unmarshal(created.Body.Bytes(), &detail)
	body, _ = json.Marshal(map[string]string{"expectedRevision": detail.Skill.Revision, "versionId": detail.Latest.ID})
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills/"+detail.Skill.ID+"/publish", admin.token, body); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	cat, err := catalogstore.NewService(h.transactions, catalog.Config{})
	if err != nil {
		t.Fatal(err)
	}
	create, err := creationstore.NewService(h.transactions, nil).WithInputConfig([]byte(strings.Repeat("P", 32)), creationstore.InputPorts(h.transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(cat)}))
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err = h.transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), w.ID, session.UserID, "合成项目", "quote-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = create.SaveInput(ctx, session, w.ID, "quote-input", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成商品", Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{}}}); err != nil {
		t.Fatal(err)
	}
	local, err := assets.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	options := BuildOptions{Transactions: h.transactions, Identity: h.svc, Catalog: cat, Creation: create, Assets: assets.New(application.AssetsConfig(h.svc, h.transactions, create), local, uploadPNGValidator{}, nil)}
	h.router = assembledMerchantRouter(t, options)
	base := "/api/v1/workspaces/" + w.ID + "/projects/" + project + "/marketing-requests"
	sent := h.call(identity.Merchant, "POST", base, token, []byte(`{"licenseRegion":"CN","draftId":"quote-input","revision":"1"}`), "Idempotency-Key", "send")
	if sent.Code != 202 {
		t.Fatal(sent.Code, sent.Body.String())
	}
	var admitted creation.Admission
	_ = json.Unmarshal(sent.Body.Bytes(), &admitted)
	path := base + "/" + admitted.VideoTaskID
	return marketingConfirmationHTTPFixture{h: h, token: token, project: project, path: path, workspace: w, session: session, admin: admin, create: create, options: options, admitted: admitted}
}

func TestMarketingStagePreviewHTTPKeepsAdmissionSeparateFromPublishedResults(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := f.path + "/stage-preview"
	response := f.h.call(identity.Merchant, "GET", path, f.token, nil)
	var body struct {
		VideoTaskID string            `json:"videoTaskId"`
		Status      string            `json:"status"`
		Script      json.RawMessage   `json:"script"`
		Keyframes   []json.RawMessage `json:"keyframes"`
	}
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(response.Body.Bytes(), &body) != nil || body.VideoTaskID != f.admitted.VideoTaskID ||
		body.Status != "pending" || len(body.Script) != 0 || body.Keyframes == nil || len(body.Keyframes) != 0 {
		t.Fatalf("admission must return a private pending view without artifacts: %d %s", response.Code, response.Body.String())
	}
	if got := f.h.call(identity.Merchant, "GET", path, "", nil); got.Code != 401 {
		t.Fatalf("anonymous preview read returned %d", got.Code)
	}
	foreign := strings.Replace(path, f.project, identity.NewID(), 1)
	if got := f.h.call(identity.Merchant, "GET", foreign, f.token, nil); got.Code != 404 {
		t.Fatalf("foreign project preview read returned %d", got.Code)
	}
	frames := path + "/keyframes/"
	if got := f.h.call(identity.Merchant, "GET", frames+identity.NewID(), "", nil); got.Code != 401 {
		t.Fatalf("anonymous keyframe read returned %d", got.Code)
	}
	if got := f.h.call(identity.Merchant, "GET", frames+"invalid", f.token, nil); got.Code != 400 {
		t.Fatalf("invalid keyframe output ID returned %d", got.Code)
	}
	if got := f.h.call(identity.Merchant, "GET", frames+identity.NewID(), f.token, nil); got.Code != 404 || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pending task returned keyframe data or a cacheable response: %d", got.Code)
	}
	audio := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/storyboard/document/versions/"
	if got := f.h.call(identity.Merchant, "GET", audio+"1/audio/uploaded-track/preview", "", nil); got.Code != 401 {
		t.Fatalf("anonymous audio read returned %d", got.Code)
	}
	if got := f.h.call(identity.Merchant, "GET", audio+"01/audio/uploaded-track/preview", f.token, nil); got.Code != 400 {
		t.Fatalf("invalid audio revision returned %d", got.Code)
	}
	if got := f.h.call(identity.Merchant, "GET", audio+"1/audio/uploaded-track/preview", f.token, nil); got.Code != 404 || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unsaved storyboard returned audio data or a cacheable response: %d", got.Code)
	}
}

func TestMarketingStageCannotConfirmProductionBeforePreviewPublishes(t *testing.T) {
	f := marketingConfirmationFixture(t)
	f.grant(t, 1000)
	quote := f.quote(t, f.path, f.token, "stage-gate-total")
	confirmed := f.h.call(identity.Merchant, "POST", f.path+"/total-quotes/"+quote.QuoteID+"/confirm", f.token, []byte(`{}`), "Idempotency-Key", "stage-gate-confirm")
	if confirmed.Code != 202 {
		t.Fatal(confirmed.Code, confirmed.Body.String())
	}
	path := strings.Split(f.path, "/marketing-requests/")[0] + "/storyboard"
	doc := f.h.call(identity.Merchant, "PUT", path+"/document", f.token, []byte(`{
		"expectedRevision":"0","expectedProjectRevision":"0",
		"content":{"schemaVersion":1,"licenseRegion":"CN","script":"编辑中的合成分镜",
		"durationMs":"6000","aspectRatio":"9:16","resolution":"720p","characters":[],"audioTracks":[],
		"shots":[{"id":"shot-1","title":"第一镜","startMs":"0","endMs":"6000","dialogue":"","characterIds":[]}]}}`))
	if doc.Code != 200 {
		t.Fatal(doc.Code, doc.Body.String())
	}
	approval := f.h.call(identity.Merchant, "POST", path+"/document/confirm", f.token, []byte(`{"expectedRevision":"1","expectedProjectRevision":"0"}`))
	if approval.Code != 200 {
		t.Fatal(approval.Code, approval.Body.String())
	}
	before := confirmationHTTPState(t, f.h.db)
	body, err := json.Marshal(map[string]string{"videoTaskId": f.admitted.VideoTaskID, "expectedRevision": "1", "expectedProjectRevision": "0"})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"budget-quotes", "production"} {
		got := f.h.call(identity.Merchant, "POST", path+"/"+action, f.token, body, "Idempotency-Key", "premature-"+action)
		if got.Code != 409 || !strings.Contains(got.Body.String(), "MARKETING_PREVIEW_NOT_READY") {
			t.Errorf("%s accepted a queued preview after document approval: %d %s", action, got.Code, got.Body.String())
		}
	}
	if after := confirmationHTTPState(t, f.h.db); after != before {
		t.Fatalf("premature action changed jobs, funds or quote facts: before %+v, after %+v", before, after)
	}
}

func TestMarketingRegenerationRejectsAnonymousAndUnpublishedOutput(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := f.path + "/stage-preview"
	body, err := json.Marshal(map[string]string{"kind": "script_and_storyboard", "outputId": identity.NewID()})
	if err != nil {
		t.Fatal(err)
	}
	before := confirmationHTTPState(t, f.h.db)
	for _, endpoint := range []string{"/regenerations", "/regeneration-quotes"} {
		if got := f.h.call(identity.Merchant, "POST", path+endpoint, "", body, "Idempotency-Key", "anonymous"); got.Code != 401 {
			t.Fatalf("anonymous regeneration %s returned %d", endpoint, got.Code)
		}
		if got := f.h.call(identity.Merchant, "POST", path+endpoint, f.token, body, "Idempotency-Key", "unpublished"); got.Code != 409 {
			t.Fatalf("regeneration %s on unpublished output returned %d %s", endpoint, got.Code, got.Body.String())
		}
	}
	confirm := path + "/regeneration-quotes/preview-increment-" + strings.Repeat("a", 64) + "/confirm"
	if got := f.h.call(identity.Merchant, "POST", confirm, f.token, []byte(`{}`), "Idempotency-Key", "bad-csrf", "X-CSRF-Token", "forged"); got.Code != 403 {
		t.Fatalf("regeneration confirmation bypassed CSRF: %d", got.Code)
	}
	if got := f.h.call(identity.Merchant, "POST", confirm, f.token, []byte(`{"maxCredits":"1"}`), "Idempotency-Key", "forged"); got.Code != 400 {
		t.Fatalf("regeneration confirmation accepted a client price: %d", got.Code)
	}
	if after := confirmationHTTPState(t, f.h.db); after != before {
		t.Fatalf("denied regeneration changed jobs, money or quotes: before %+v, after %+v", before, after)
	}
}

func TestMarketingQuoteHTTPUsesAdminPlanAndRejectsForgedQuantitiesAndForeignConfirmations(t *testing.T) {
	f := marketingConfirmationFixture(t)
	h, token, project, path := f.h, f.token, f.project, f.path
	w, session, admin, options, admitted := f.workspace, f.session, f.admin, f.options, f.admitted
	ctx := context.Background()
	var err error
	summary := h.call(identity.Merchant, "GET", path+"/quote-summary", token, nil)
	if summary.Code != 200 {
		t.Fatal("summary route unavailable", summary.Code, summary.Body.String())
	}
	var reviewed application.MarketingQuoteSummary
	_ = json.Unmarshal(summary.Body.Bytes(), &reviewed)
	if reviewed.Plan.MaxShots != 2 || summary.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("untrusted or cacheable plan", reviewed)
	}
	body, _ := json.Marshal(map[string]any{"summaryDigest": reviewed.Digest, "maxCredits": "1", "maxShots": 1})
	if got := h.call(identity.Merchant, "POST", path+"/total-quotes", token, body, "Idempotency-Key", "forged"); got.Code != 400 {
		t.Fatal("client price/quantity override", got.Code, got.Body.String())
	}
	body, _ = json.Marshal(map[string]string{"summaryDigest": reviewed.Digest})
	quoted := h.call(identity.Merchant, "POST", path+"/total-quotes", token, body, "Idempotency-Key", "total")
	if quoted.Code != 200 {
		t.Fatal(quoted.Code, quoted.Body.String())
	}
	var quote application.MarketingTotalQuote
	_ = json.Unmarshal(quoted.Body.Bytes(), &quote)
	if quote.MaxCredits != "110" {
		t.Fatal(quote)
	}
	confirmed := path + "/total-quotes/" + quote.QuoteID + "/confirm"
	if got := h.call(identity.Merchant, "POST", confirmed, token, []byte(`{}`), "Idempotency-Key", "confirm", "X-CSRF-Token", "forged"); got.Code != 403 {
		t.Fatal("confirmation bypassed CSRF", got.Code)
	}
	if err = billingstore.NewService(h.transactions, nil).Grant(ctx, session, w.ID, "http-plan-grant", 1000); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{strings.Replace(confirmed, admitted.VideoTaskID, identity.NewID(), 1), strings.Replace(confirmed, project, identity.NewID(), 1), strings.Replace(confirmed, w.ID, identity.NewID(), 1)} {
		if got := h.call(identity.Merchant, "POST", target, token, []byte(`{}`), "Idempotency-Key", "wrong"); got.Code < 400 || got.Code >= 500 {
			t.Fatal("foreign confirmation accepted", got.Code, got.Body.String())
		}
	}
	for _, key := range []string{"confirm", "confirm", "other-confirm"} {
		if got := h.call(identity.Merchant, "POST", confirmed, token, []byte(`{}`), "Idempotency-Key", key); got.Code != 202 {
			t.Fatal(got.Code, got.Body.String())
		}
	}
	balance, err := billingstore.NewService(h.transactions, nil).GetBalance(ctx, session, w.ID)
	if err != nil || balance.Reserved != 110 {
		t.Fatal("HTTP confirm duplicated reservation", balance, err)
	}
	h.router = assembledAdminRouter(t, options)
	if got := h.call(identity.Admin, "GET", path+"/quote-summary", admin.token, nil); got.Code != 404 {
		t.Fatal("admin exposes merchant summary", got.Code)
	}
}

func TestMarketingWaitRecoveryHTTPRejectsInitialQuoteAndForgedInput(t *testing.T) {
	f := marketingConfirmationFixture(t)
	h := f.h
	if got := h.call(identity.Merchant, "GET", f.path+"/wait-recovery", "", nil); got.Code != 401 {
		t.Fatal("recovery discovery accepted a missing session", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", f.path+"/wait-recovery", f.token, nil); got.Code != 409 || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("scoped recovery must reject the current unscoped initial wait", got.Code, got.Body.String())
	}
	foreign := strings.Replace(f.path, f.project, identity.NewID(), 1)
	if got := h.call(identity.Merchant, "GET", foreign+"/wait-recovery", f.token, nil); got.Code != 404 {
		t.Fatal("recovery discovery did not enforce project scope", got.Code, got.Body.String())
	}
	quotePath := f.path + "/wait-recovery-quotes"
	body := []byte(`{"expiryEventId":"` + identity.NewID() + `","projectRevision":"0","maxCredits":"1"}`)
	if got := h.call(identity.Merchant, "POST", quotePath, f.token, body, "Idempotency-Key", "untrusted-price"); got.Code != 400 {
		t.Fatal("recovery quote accepted a client price", got.Code, got.Body.String())
	}
	confirm := quotePath + "/wait-recovery-" + strings.Repeat("0", 64) + "/confirm"
	if got := h.call(identity.Merchant, "POST", confirm, f.token, []byte(`{}`), "Idempotency-Key", "bad-csrf", "X-CSRF-Token", "forged"); got.Code != 403 {
		t.Fatal("recovery confirmation bypassed the browser policy", got.Code, got.Body.String())
	}
	uid, member := f.member(t, "member")
	if got := h.call(identity.Merchant, "GET", f.path+"/wait-recovery", member, nil); got.Code != 409 || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("member discovery did not enforce the active wait scope", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "POST", confirm, member, []byte(`{}`), "Idempotency-Key", "member-guess"); got.Code != 404 {
		t.Fatal("member confirmation accepted a missing quote", got.Code, got.Body.String())
	}
	if _, err := h.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.workspace.ID, uid); err != nil {
		t.Fatal(err)
	}
	if got := h.call(identity.Merchant, "GET", f.path+"/wait-recovery", member, nil); got.Code != 404 {
		t.Fatal("removed member reached recovery discovery", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "POST", quotePath+"/not-a-recovery-quote/confirm", f.token, []byte(`{}`), "Idempotency-Key", "bad-quote-id"); got.Code != 400 {
		t.Fatal("confirmation accepted a malformed recovery quote ID", got.Code, got.Body.String())
	}
}

func TestProjectWaitRecoveryDiscoveryIsPrivateAndReadOnly(t *testing.T) {
	f := marketingConfirmationFixture(t)
	h := f.h
	path := strings.Split(f.path, "/marketing-requests/")[0] + "/wait-recoveries"
	before := confirmationHTTPState(t, h.db)
	got := h.call(identity.Merchant, "GET", path, f.token, nil)
	if got.Code != 200 || strings.TrimSpace(got.Body.String()) != `{"items":[],"nextCursor":null}` || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("initial quote wait was not excluded from recovery discovery", got.Code, got.Body.String())
	}
	for _, query := range []string{"?after=", "?after=invalid", "?task=other"} {
		if got := h.call(identity.Merchant, "GET", path+query, f.token, nil); got.Code != 400 {
			t.Fatal("invalid discovery cursor accepted", got.Code, got.Body.String())
		}
	}
	if got := h.call(identity.Merchant, "GET", strings.Replace(path, f.project, identity.NewID(), 1), f.token, nil); got.Code != 404 {
		t.Fatal("foreign project was accepted", got.Code, got.Body.String())
	}
	uid, member := f.member(t, "member")
	if got := h.call(identity.Merchant, "GET", path, member, nil); got.Code != 200 ||
		strings.TrimSpace(got.Body.String()) != `{"items":[],"nextCursor":null}` || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("member saw an initial wait as a recoverable task", got.Code, got.Body.String())
	}
	if _, err := h.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.workspace.ID, uid); err != nil {
		t.Fatal(err)
	}
	if got := h.call(identity.Merchant, "GET", path, member, nil); got.Code != 404 {
		t.Fatal("removed member reached project recovery discovery", got.Code, got.Body.String())
	}
	if before != confirmationHTTPState(t, h.db) {
		t.Fatal("opening project wait recovery changed execution or money")
	}
}
