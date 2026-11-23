package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func prepareHTTPBatchWorkGraph(t *testing.T, f marketingConfirmationHTTPFixture, service *application.Service, taskID, key string) workflow.DAG {
	t.Helper()
	ctx := context.Background()
	var intent creation.StageIntent
	if err := f.h.transactions.WithWorkspaceTx(ctx, f.session, f.workspace.ID, func(tx *sql.Tx) error {
		var err error
		intent, err = f.create.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.workspace.ID,
			creation.IntentInput{ProjectRef: f.project, VideoTaskID: taskID, Stage: "production", Key: key})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var tier string
	if err := f.h.db.QueryRow(`SELECT tier_id::text FROM platform_capability_tier_versions WHERE state='published' ORDER BY created_at,id LIMIT 1`).Scan(&tier); err != nil {
		t.Fatal(err)
	}
	quote := application.QuoteRequest{ID: key, WorkspaceID: f.workspace.ID, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: tier, Quantity: "1"}
	if _, err := service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatalf("create quote %s: %v", key, err)
	}
	if err := service.ConfirmQuoteAndSubmit(ctx, f.session, f.workspace.ID, f.project, quote.ID, key); err != nil {
		t.Fatalf("confirm quote %s: %v", key, err)
	}
	job, found, err := workflowstore.NewLeases(f.h.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	var graph workflow.DAG
	if err := workflowstore.WithinLeaseTx(ctx, f.h.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			var err error
			graph, err = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return graph
}

func TestWorkReviewIndexRouteRequiresCurrentWorkspace(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/works"
	var page struct{ Items []json.RawMessage }
	ok := f.h.call(identity.Merchant, http.MethodGet, path, f.token, nil)
	if ok.Code != 200 || ok.Header().Get("Cache-Control") != "private, no-store" || json.Unmarshal(ok.Body.Bytes(), &page) != nil || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("unexpected empty work index: %d %s", ok.Code, ok.Body.String())
	}
	for _, tc := range []struct {
		path, token string
		status      int
	}{
		{path, "", 401},
		{path + "?after=invalid", f.token, 400},
		{path + "?after=" + identity.NewID() + "&after=" + identity.NewID(), f.token, 400},
		{"/api/v1/workspaces/" + identity.NewID() + "/works", f.token, 404},
	} {
		if got := f.h.call(identity.Merchant, http.MethodGet, tc.path, tc.token, nil); got.Code != tc.status {
			t.Fatalf("work index gate returned %d, want %d: %s", got.Code, tc.status, got.Body.String())
		}
	}
}

func TestWorkReviewIndexProjectsBatchVariantIdentity(t *testing.T) {
	f := marketingConfirmationFixture(t)
	ctx := context.Background()
	refs := creationstore.ReferenceQueries{Skill: func(ctx context.Context, tx *sql.Tx, id string) (catalog.DraftSkill, error) {
		return catalogstore.DraftSkillQuery(f.options.Catalog)(ctx, tx, id)
	}}
	create := f.create
	billing := billingstore.NewService(f.h.transactions, nil)
	service := application.New(f.h.transactions, billing, create, f.options.Assets, nil, nil).WithAdmissionReferences(refs)
	if err := billing.Grant(ctx, f.session, f.workspace.ID, "http-batch-credits", 100); err != nil {
		t.Fatal(err)
	}
	draft, err := create.SaveInput(ctx, f.session, f.workspace.ID, "http-batch-input", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "批量 HTTP 复核", Preferences: map[string]json.RawMessage{}}})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := service.SubmitMarketingInput(ctx, f.session, f.workspace.ID, creation.AdmissionInput{ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, LicenseRegion: "CN", Key: "http-batch-parent", Batch: true})
	if err != nil {
		t.Fatal(err)
	}
	var intent creation.StageIntent
	if err := f.h.transactions.WithWorkspaceTx(ctx, f.session, f.workspace.ID, func(tx *sql.Tx) error {
		var err error
		intent, err = create.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.workspace.ID, creation.IntentInput{ProjectRef: f.project, VideoTaskID: parent.VideoTaskID, Stage: "variants"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	set, err := service.ConfirmVariantTasks(ctx, f.session, f.workspace.ID, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "http-variants", VariantKeys: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range set.Tasks {
		graph := prepareHTTPBatchWorkGraph(t, f, service, task.ID, "http-graph-"+task.VariantKey)
		if _, err := service.PrepareWorkVersion(ctx, f.session, f.workspace.ID, f.project, application.WorkVersionInput{GraphID: graph.ID, NodeKey: "compose"}); err != nil {
			t.Fatal(err)
		}
	}
	response := f.h.call(identity.Merchant, http.MethodGet, "/api/v1/workspaces/"+f.workspace.ID+"/works", f.token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("batch work list returned %d: %s", response.Code, response.Body.String())
	}
	var page struct {
		Items []struct {
			TaskKind   string `json:"taskKind"`
			VariantKey string `json:"variantKey"`
		} `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range page.Items {
		if item.TaskKind != "variant" || item.VariantKey == "" || seen[item.VariantKey] {
			t.Fatalf("HTTP batch identity collapsed: %+v", page.Items)
		}
		seen[item.VariantKey] = true
	}
	if len(seen) != 2 {
		t.Fatalf("HTTP batch identity missing: %+v", page.Items)
	}
}

func TestWorkPackageRouteRequiresMerchantSessionAndSelection(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/work-package"
	for _, test := range []struct {
		name, token string
		status      int
		headers     []string
		body        string
	}{
		{"anonymous", "", http.StatusUnauthorized, nil, `{"items":[]}`},
		{"cross_origin", f.token, http.StatusForbidden, []string{"Origin", "https://other.invalid"}, `{"items":[]}`},
		{"unknown_item", f.token, http.StatusOK, nil, `{"items":[{"workVersionId":"00000000-0000-4000-8000-000000000001","taskId":"00000000-0000-4000-8000-000000000002","fileId":"00000000-0000-4000-8000-000000000003","fileVersionId":"00000000-0000-4000-8000-000000000004","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := f.h.call(identity.Merchant, http.MethodPost, path, test.token, []byte(test.body), test.headers...)
			if got.Code != test.status {
				t.Fatalf("work package route returned %d, want %d: %s", got.Code, test.status, got.Body.String())
			}
			if test.name == "unknown_item" {
				var response struct{ Restricted []string `json:"restricted"` }
				if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil || len(response.Restricted) != 1 || response.Restricted[0] != "00000000-0000-4000-8000-000000000001" {
					t.Fatalf("unknown item was not returned as restricted: %s", got.Body.String())
				}
			}
		})
	}
	got := f.h.call(identity.Merchant, http.MethodPost, path, f.token, []byte(`{"items":[]}`))
	if got.Code != http.StatusBadRequest || errorCode(t, got) != "INVALID_INPUT" {
		t.Fatalf("empty work package selection returned %d %s", got.Code, got.Body.String())
	}
}

func TestWorkReviewRouteRequiresMerchantSessionAndExactVersion(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/works/"
	version := path + identity.NewID()
	for _, test := range []struct {
		name, path, token, code string
		status                  int
		headers                 []string
	}{
		{"anonymous", version, "", "UNAUTHENTICATED", 401, nil},
		{"cross_origin", version, f.token, "ORIGIN_REJECTED", 403, []string{"Origin", "https://other.invalid"}},
		{"missing_version", version, f.token, "NOT_FOUND", 404, nil},
		{"no_latest_alias", path + "latest", f.token, "INVALID_INPUT", 400, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := f.h.call(identity.Merchant, http.MethodGet, test.path, test.token, nil, test.headers...)
			if got.Code != test.status || errorCode(t, got) != test.code || got.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("unexpected review response: %d %v %s", got.Code, got.Header(), got.Body.String())
			}
		})
	}
}

func TestSampleContinuationRouteRequiresSameOriginAndConfiguredExecution(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/works/" + identity.NewID() + "/sample-continuation"
	body := []byte(`{"taskId":"` + f.admitted.VideoTaskID + `","file":{"fileId":"` + identity.NewID() + `","fileVersionId":"` + identity.NewID() + `","sha256":"` + strings.Repeat("a", 64) + `"},"storyboardRevision":"1","projectRevision":"0","storyboardDigest":"` + strings.Repeat("b", 64) + `"}`)
	for _, tc := range []struct {
		token, code string
		status      int
		headers     []string
	}{
		{"", "UNAUTHENTICATED", 401, nil},
		{f.token, "ORIGIN_REJECTED", 403, []string{"Origin", "https://other.invalid"}},
		{f.token, "CSRF_REJECTED", 403, []string{"X-CSRF-Token", "wrong"}},
		{f.token, "STORYBOARD_UNAVAILABLE", 503, nil},
	} {
		got := f.h.call(identity.Merchant, http.MethodPost, path, tc.token, body, append([]string{"Idempotency-Key", identity.NewID()}, tc.headers...)...)
		if got.Code != tc.status || errorCode(t, got) != tc.code || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected continuation response: %d %v %s", got.Code, got.Header(), got.Body.String())
		}
	}
}

func TestWorkFileRouteRequiresMerchantSessionAndExactPurpose(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/works/" + identity.NewID() + "/file"
	query := url.Values{
		"taskId":        {f.admitted.VideoTaskID},
		"fileId":        {identity.NewID()},
		"fileVersionId": {identity.NewID()},
		"sha256":        {strings.Repeat("a", 64)},
		"purpose":       {"review_playback"},
	}
	exact := path + "?" + query.Encode()
	for _, test := range []struct {
		name, path, token, code string
		status                  int
		headers                 []string
	}{
		{"anonymous", exact, "", "UNAUTHENTICATED", 401, nil},
		{"cross_origin", exact, f.token, "ORIGIN_REJECTED", 403, []string{"Origin", "https://other.invalid"}},
		{"absent_work", exact, f.token, "NOT_FOUND", 404, []string{"Range", "bytes=0-2047"}},
		{"omitted_identity", path + "?purpose=review_playback", f.token, "INVALID_INPUT", 400, nil},
		{"duplicate_purpose", exact + "&purpose=original_download", f.token, "INVALID_INPUT", 400, nil},
		{"material_reuse_is_not_a_byte_purpose", strings.Replace(exact, "review_playback", "material_reuse", 1), f.token, "INVALID_INPUT", 400, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := f.h.call(identity.Merchant, http.MethodGet, test.path, test.token, nil, test.headers...)
			if got.Code != test.status || errorCode(t, got) != test.code || got.Header().Get("Cache-Control") != "private, no-store" ||
				got.Header().Get("Content-Range") != "" || got.Header().Get("Content-Disposition") != "" {
				t.Fatalf("unexpected withheld response: %d %v %s", got.Code, got.Header(), errorCode(t, got))
			}
		})
	}
}

func TestWorkActionRoutesRequireMerchantSessionCSRFAndExactVersion(t *testing.T) {
	f := marketingConfirmationFixture(t)
	base := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/works/"
	file := `"file":{"fileId":"` + identity.NewID() + `","fileVersionId":"` + identity.NewID() + `","sha256":"` + strings.Repeat("a", 64) + `"}`
	for path, field := range map[string]string{"acceptance": `"expectedRevision":"0"`, "quality-appeals": `"reasonCode":"PRICE_MISMATCH"`} {
		t.Run(path, func(t *testing.T) {
			target := base + identity.NewID() + "/" + path
			key := identity.NewID()
			body := []byte("{" + file + "," + field + "}")
			for _, tc := range []struct {
				token, code string
				status      int
				body        []byte
				headers     []string
			}{
				{"", "UNAUTHENTICATED", 401, body, []string{"Idempotency-Key", key}},
				{f.token, "CSRF_REJECTED", 403, body, []string{"Idempotency-Key", key, "X-CSRF-Token", "invalid"}},
				{f.token, "INVALID_INPUT", 400, body, nil},
				{f.token, "INVALID_INPUT", 400, []byte("{" + file + "," + field + `,"workVersionId":"spoof"}`), []string{"Idempotency-Key", key}},
				{f.token, "NOT_FOUND", 404, body, []string{"Idempotency-Key", key}},
			} {
				got := f.h.call(identity.Merchant, http.MethodPost, target, tc.token, tc.body, tc.headers...)
				if got.Code != tc.status || errorCode(t, got) != tc.code || got.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatalf("wanted %s, got %d %s", tc.code, got.Code, got.Body.String())
				}
			}
		})
	}
}

func TestWorkHistoryRouteRequiresCurrentWorkspaceAndScopedWork(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/works/" + identity.NewID() + "/versions"
	for _, want := range []struct {
		path, token, code string
		status            int
	}{
		{path, "", "UNAUTHENTICATED", 401},
		{path + "?after=invalid", f.token, "INVALID_INPUT", 400},
		{path, f.token, "NOT_FOUND", 404},
	} {
		got := f.h.call(identity.Merchant, http.MethodGet, want.path, want.token, nil)
		if got.Code != want.status || errorCode(t, got) != want.code || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("work history returned %d, want %d: %s", got.Code, want.status, got.Body.String())
		}
	}
}
