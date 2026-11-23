package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/testutil/stagefixture"
)

func TestNativeTimelineHTTPPreviewUsesOriginalTaskAndDoesNotWrite(t *testing.T) {
	f := marketingConfirmationFixture(t, catalog.StaticProductProfile())
	h := f.h
	var summary application.MarketingQuoteSummary
	got := h.call(identity.Merchant, "GET", f.path+"/quote-summary", f.token, nil)
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &summary) != nil {
		t.Fatal("summary", got.Code)
	}
	raw, _ := json.Marshal(map[string]string{"summaryDigest": summary.Digest})
	got = h.call(identity.Merchant, "POST", f.path+"/total-quotes", f.token, raw, "Idempotency-Key", "native-original-total")
	var quote application.MarketingTotalQuote
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &quote) != nil {
		t.Fatal("quote", got.Code)
	}
	if err := billingstore.NewService(h.transactions, nil).Grant(context.Background(), f.session, f.workspace.ID, "native-http-grant", 1000); err != nil {
		t.Fatal(err)
	}
	got = h.call(identity.Merchant, "POST", f.path+"/total-quotes/"+quote.QuoteID+"/confirm", f.token, []byte(`{}`), "Idempotency-Key", "native-original-confirm")
	if got.Code != 202 {
		t.Fatal("confirm", got.Code)
	}
	refs := creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(f.options.Catalog), DocumentDependencies: application.StoryboardDependencies(f.options.Assets, f.create)}
	refs.DocumentAccess = application.StoryboardAlignmentAccess(f.create, func() time.Time { return *f.h.now })
	configured, err := creationstore.NewService(h.transactions, nil, refs).WithInputConfig([]byte(strings.Repeat("P", 32)), creationstore.InputPorts(h.transactions, refs))
	if err != nil {
		t.Fatal(err)
	}
	f.options.Creation = configured
	options, err := apiserver.BuildMerchantDependencies(f.options)
	if err != nil {
		t.Fatal(err)
	}
	h.router = validateContractResponses(t, NewMerchantRouter(options), "merchant")
	cues := []creation.StoryboardCaptionCue{}
	p := summary.ProductionProfile
	audioFile, audioVersion, audioDigest := identity.NewID(), identity.NewID(), strings.Repeat("c", 64)
	if _, err := h.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic timeline audio',clock_timestamp())`, audioFile, f.workspace.ID, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"audio","contentType":"audio/wav","durationSeconds":7,"streams":1}','dev-media-v1',clock_timestamp())`, audioVersion, f.workspace.ID, audioFile, audioDigest); err != nil {
		t.Fatal(err)
	}
	if _, err := f.options.Assets.CreateLicense(context.Background(), f.session, f.workspace.ID, assets.LicenseInput{
		SubjectType: "file", SubjectID: audioVersion, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN",
		StartsAt: h.now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: h.now.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:timeline-http",
	}); err != nil {
		t.Fatal(err)
	}
	c := creation.StoryboardContent{SchemaVersion: 2, LicenseRegion: "CN", Script: "原始商品", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Shots: []creation.StoryboardShot{{ID: "first", Title: "开场", StartMs: "0", EndMs: "2400", CharacterIDs: []string{}}, {ID: "second", Title: "结尾", StartMs: "2400", EndMs: "6000", CharacterIDs: []string{}}}, Characters: []creation.StoryboardCharacter{}, AudioTracks: []creation.StoryboardAudio{}, CaptionCues: &cues, ProductionProfile: &creation.StoryboardProfileReference{SkillVersionID: p.SkillVersionID, ProfileKey: p.Profile.Key, Digest: p.Digest}}
	gain := 900
	c.AudioTracks = []creation.StoryboardAudio{{
		ID: "music", FileVersionID: audioVersion, FileSHA256: audioDigest, Role: "background_music", GainMilli: &gain,
		StartMs: "0", EndMs: "6000", OffsetMs: "500",
	}}
	base := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/storyboard"
	raw, _ = json.Marshal(creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: c})
	got = h.call(identity.Merchant, "PUT", base+"/document", f.token, raw)
	if got.Code != 200 {
		t.Fatal("draft", got.Code, got.Body.String())
	}
	counts := func() string {
		var v string
		err := h.db.QueryRow(`SELECT jsonb_build_array((SELECT count(*) FROM creation_storyboard_versions),(SELECT count(*) FROM billing_quotes),(SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM asset_license_derivations))::text`).Scan(&v)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := counts()
	raw, _ = json.Marshal(map[string]string{"videoTaskId": f.admitted.VideoTaskID, "expectedRevision": "1", "expectedProjectRevision": "0"})
	path := base + "/native-video-plan"
	var candidate application.NativeVideoPlanCandidate
	for i := 0; i < 2; i++ {
		got = h.call(identity.Merchant, "POST", path, f.token, raw)
		if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(got.Body.Bytes(), &candidate) != nil || candidate.Plan.TotalNativeSeconds != "7" {
			t.Fatal("preview", got.Code, got.Body.String())
		}
	}
	if counts() != before {
		t.Fatal("preview persisted side effects")
	}
	if got = h.call(identity.Merchant, "POST", path, f.token, raw, "X-CSRF-Token", "wrong"); got.Code != 403 {
		t.Fatal("CSRF", got.Code)
	}
	if got = h.call(identity.Merchant, "POST", path, f.token, []byte(strings.Replace(string(raw), `"expectedRevision":"1"`, `"expectedRevision":"0"`, 1))); got.Code != 409 {
		t.Fatal("stale source", got.Code)
	}
	if got = h.call(identity.Merchant, "POST", path, f.token, []byte(strings.Replace(string(raw), f.admitted.VideoTaskID, identity.NewID(), 1))); got.Code != 404 {
		t.Fatal("foreign task", got.Code)
	}
	if got = h.call(identity.Merchant, "POST", path, f.token, []byte(strings.TrimSuffix(string(raw), "}")+`,"nativeSeconds":2}`)); got.Code != 400 {
		t.Fatal("browser quantity override", got.Code)
	}
	if counts() != before {
		t.Fatal("rejected preview persisted side effects")
	}

	c.NativeVideoPlan = &candidate.Plan
	raw, _ = json.Marshal(creation.DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "0", Content: c})
	got = h.call(identity.Merchant, "PUT", base+"/document", f.token, raw)
	var doc creation.StoryboardDocument
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &doc) != nil {
		t.Fatal("save native plan", got.Code, got.Body.String())
	}
	check, err := f.options.Assets.RunProjectLicenseCheck(context.Background(), f.session, f.workspace.ID, f.project, doc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.options.Assets.ConfirmProjectLicenseCheck(context.Background(), f.session, f.workspace.ID, f.project, check.ID, doc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	got = h.call(identity.Merchant, "POST", base+"/document/confirm", f.token, raw)
	if got.Code != 200 {
		t.Fatal("confirm storyboard", got.Code, got.Body.String())
	}
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "preview-files"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := stagefixture.PublishMarketingPreview(ctx, h.transactions, objects, f.workspace.ID, f.project, f.admitted.VideoTaskID, f.session.UserID); err != nil {
		t.Fatal("publish prerequisite preview", err)
	}
	reader := h.admin("native-timeline-reader@example.test", "video_task.read")
	adminOptions, err := apiserver.BuildAdminDependencies(f.options)
	if err != nil {
		t.Fatal(err)
	}
	merchantRouter := h.router
	h.router = validateContractResponses(t, NewAdminRouter(adminOptions), "admin")
	response := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/"+f.admitted.VideoTaskID, reader.token, nil)
	h.router = merchantRouter
	var timeline monitoring.TaskTimeline
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &timeline) != nil {
		t.Fatal("read admin timeline", response.Code, response.Body.String())
	}
	if timeline.AttemptsVisible {
		t.Fatal("video task read grant exposed provider attempts")
	}
	callReader := h.admin("native-timeline-call-reader@example.test", "video_task.read", "ai_call.read")
	h.router = validateContractResponses(t, NewAdminRouter(adminOptions), "admin")
	permitted := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/"+f.admitted.VideoTaskID, callReader.token, nil)
	h.router = merchantRouter
	var permittedTimeline monitoring.TaskTimeline
	if permitted.Code != 200 || json.Unmarshal(permitted.Body.Bytes(), &permittedTimeline) != nil || !permittedTimeline.AttemptsVisible {
		t.Fatal("provider attempt permission not reflected in timeline", permitted.Code, permitted.Body.String())
	}
	var checkedPublications int
	for _, event := range timeline.Events {
		if event.Kind != "script" && event.Kind != "keyframe" {
			continue
		}
		var completedAt, recordedAt time.Time
		err := h.db.QueryRow(`SELECT r.created_at,t.recorded_at
			FROM creation_stage_publications p
			JOIN workflow_job_results r ON r.workspace_id=p.workspace_id AND r.id=p.result_id
			JOIN workflow_job_timing_events t ON t.workspace_id=r.workspace_id AND t.job_id=r.job_id AND t.fence=r.fence AND t.kind='closed'
			WHERE p.workspace_id=$1 AND p.output_id=$2`, f.workspace.ID, event.ID).Scan(&completedAt, &recordedAt)
		if err != nil || !event.OccurredAt.Equal(completedAt) || !event.RecordedAt.Equal(recordedAt) {
			t.Fatalf("%s event must use the original publication result and its recorded closure, got %s/%s want %s/%s (query: %v)", event.Kind, event.OccurredAt, event.RecordedAt, completedAt, recordedAt, err)
		}
		checkedPublications++
	}
	if checkedPublications != 2 {
		t.Fatalf("expected two published stage events, got %d", checkedPublications)
	}
	if err := h.transactions.WithWorkspaceTx(ctx, f.session, f.workspace.ID, func(tx *sql.Tx) error {
		_, err := options.Production.ReconcileTaskOutcomeTx(ctx, tx, f.workspace.ID, f.admitted.VideoTaskID, application.TaskOutcomeTrigger{})
		return err
	}); err != nil {
		t.Fatal("reconcile prerequisite preview", err)
	}
	input := map[string]string{"videoTaskId": f.admitted.VideoTaskID, "expectedRevision": doc.Revision, "expectedProjectRevision": doc.ProjectRevision}
	raw, _ = json.Marshal(input)
	got = h.call(identity.Merchant, "POST", base+"/budget-quotes", f.token, raw, "Idempotency-Key", "native-production-quote")
	var productionQuote application.StoryboardBudgetQuote
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &productionQuote) != nil {
		t.Fatal("production quote", got.Code, got.Body.String())
	}
	if productionQuote.QuoteID != "" {
		input["quoteId"] = productionQuote.QuoteID
	}
	raw, _ = json.Marshal(input)
	got = h.call(identity.Merchant, "POST", base+"/production", f.token, raw, "Idempotency-Key", "native-production-release")
	if got.Code != 202 {
		t.Fatal("production release", got.Code, got.Body.String())
	}
	var release struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &release); err != nil || release.ID == "" {
		t.Fatal("production release identity", err, got.Body.String())
	}
	adminRouter := validateContractResponses(t, NewAdminRouter(adminOptions), "admin")
	h.router = adminRouter
	response = h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/"+f.admitted.VideoTaskID, reader.token, nil)
	list := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?taskId="+f.admitted.VideoTaskID, reader.token, nil)
	h.router = merchantRouter
	var execution struct {
		Items []struct {
			Specification *struct {
				StoryboardRevision, DurationMs, AspectRatio, Resolution string
			}
		}
	}
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &execution) != nil || len(execution.Items) != 1 ||
		execution.Items[0].Specification == nil {
		t.Fatalf("list did not show the authoritative production specification: %d %s", list.Code, list.Body.String())
	}
	spec := execution.Items[0].Specification
	if spec.StoryboardRevision != doc.Revision || spec.DurationMs != "6000" || spec.AspectRatio != "9:16" ||
		spec.Resolution != "720p" || strings.Contains(list.Body.String(), c.Script) || strings.Contains(list.Body.String(), audioVersion) {
		t.Fatalf("list did not return only the frozen production specification: %s", list.Body.String())
	}
	var storyboardTimeline monitoring.TaskTimeline
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &storyboardTimeline) != nil {
		t.Fatal("read released storyboard from admin timeline", response.Code, response.Body.String())
	}
	var releases int
	for _, event := range storyboardTimeline.Events {
		if event.Kind != "storyboard_release" {
			continue
		}
		releases++
		if event.ID != release.ID || event.JobID == "" || event.Phase != "production" || event.Revision != doc.Revision ||
			event.Storyboard == nil || len(event.Storyboard.Shots) != 2 || len(event.Storyboard.AudioTracks) != 1 ||
			event.Storyboard.Shots[0].ID != "first" || event.Storyboard.Shots[0].EndMS != "2400" ||
			event.Storyboard.Shots[1].ID != "second" || event.Storyboard.Shots[1].StartMS != "2400" || event.Storyboard.Shots[1].EndMS != "6000" {
			t.Fatalf("unexpected release event %+v", event)
		}
		if want := (creation.TaskTimelineAudioTrack{ID: "music", Role: "background_music", StartMS: "0", EndMS: "6000", OffsetMS: "500"}); event.Storyboard.AudioTracks[0] != want {
			t.Fatalf("audio track %+v, want %+v", event.Storyboard.AudioTracks[0], want)
		}
	}
	if releases != 1 || strings.Contains(response.Body.String(), c.Script) || strings.Contains(response.Body.String(), audioVersion) {
		t.Fatalf("expected one release event with only safe metadata, got %d", releases)
	}
	before = counts()
	statusPath := base + "/production/" + f.admitted.VideoTaskID + "/"
	got = h.call(identity.Merchant, "GET", statusPath+doc.Revision, f.token, nil)
	var status application.StoryboardProductionStatus
	if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(got.Body.Bytes(), &status) != nil || status.Revision != doc.Revision || status.Status != "queued" || status.CaptionCount == nil || *status.CaptionCount != 0 || len(status.Shots) != 2 || status.Shots[0].NativeSeconds != 3 || status.Shots[0].FileVersionID != "" || status.AudioTracks == nil {
		t.Fatal("read scoped production", got.Code, got.Body.String())
	}
	for _, example := range []struct {
		path  string
		token string
		code  int
	}{
		{statusPath + doc.Revision, "", 401},
		{statusPath + "1", f.token, 404},
		{statusPath + "01", f.token, 400},
		{base + "/production/" + identity.NewID() + "/" + doc.Revision, f.token, 404},
		{strings.Replace(statusPath, f.project, identity.NewID(), 1) + doc.Revision, f.token, 404},
	} {
		if got = h.call(identity.Merchant, "GET", example.path, example.token, nil); got.Code != example.code {
			t.Fatal("production status response", got.Code, "want", example.code)
		}
	}
	if counts() != before {
		t.Fatal("production status persisted side effects")
	}
	if _, err = h.db.Exec(`UPDATE workspaces SET restricted_at=now(),restriction_reason='synthetic status restriction',restricted_by=$1 WHERE id=$2`, f.admin.session.UserID, f.workspace.ID); err != nil {
		t.Fatal(err)
	}
	if got = h.call(identity.Merchant, "GET", statusPath+doc.Revision, f.token, nil); got.Code != 200 {
		t.Fatal("workspace generation restriction blocked existing status", got.Code)
	}
}
