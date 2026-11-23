package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/internal/testutil/stagefixture"
	"dianying.local/backend/internal/workflow"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type m1RoundTrip func(*http.Request) (*http.Response, error)

func (f m1RoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type m1TestValidator struct{}

func (m1TestValidator) Validate(context.Context, string, string) (filevault.Media, error) {
	return filevault.Media{}, filevault.ErrMediaInvalid
}
func m1GenerationFixture(t *testing.T, requester ...func(admissionFixture) identity.Session) (admissionFixture, creation.Admission, M1GenerationConfig) {
	return m1GenerationFixtureWithInput(t, nil, requester...)
}
func m1GenerationFixtureWithInput(t *testing.T, mutate func(admissionFixture, *creation.InputContent), requester ...func(admissionFixture) identity.Session) (admissionFixture, creation.Admission, M1GenerationConfig) {
	return m1GenerationFixtureWithPlan(t, mutate, nil, requester...)
}
func m1GenerationFixtureWithPlan(t *testing.T, mutate func(admissionFixture, *creation.InputContent), planChange func(*catalog.MarketingPlan), requester ...func(admissionFixture) identity.Session) (admissionFixture, creation.Admission, M1GenerationConfig) {
	t.Helper()
	return m1GenerationFixtureWithMetering(t, mutate, planChange, m1MeteringFixture{VideoUnit: "second"}, requester...)
}
func m1GenerationFixtureWithMetering(t *testing.T, mutate func(admissionFixture, *creation.InputContent), planChange func(*catalog.MarketingPlan), metering m1MeteringFixture, requester ...func(admissionFixture) identity.Session) (admissionFixture, creation.Admission, M1GenerationConfig) {
	t.Helper()
	finishTotal := testutil.FixturePhase(t, "m1.total")
	defer finishTotal()
	f := admissionFixtureFor(t, meteringMigrationSources(t, metering.LegacyQuantity)...)
	if metering.LegacyQuantity {
		prepareLegacyMeteringEvidence(t, f.db)
	}
	finishSeed := testutil.FixturePhase(t, "m1.seed")
	defer finishSeed()
	refs := f.service.admissionReferences
	refs.DocumentDependencies = StoryboardDependencies(f.service.assets, f.creation)
	configured, e := creationstore.NewService(f.transactions, f.now, refs).WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(f.transactions, refs))
	if e != nil {
		t.Fatal(e)
	}
	f.creation = configured
	f.service.creation = configured
	f.service = f.service.WithAdmissionReferences(refs)
	ctx := context.Background()
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	params, e := platformconfigstore.NewService(f.transactions, f.now)
	if e != nil {
		t.Fatal(e)
	}
	f.service.parameters = params
	actor, e := catalogtest.Admin(ctx, f.db, "m1-stage-fixture@example.test")
	if e != nil {
		t.Fatal(e)
	}
	tiers := map[string]catalogtest.ChainIDs{}
	for _, item := range []struct{ stage, capability, unit, model, spec string }{
		{"script", "script.generate", "request", "qwen-plus-2025-12-01", `{"durationMs":"6000","aspectRatio":"9:16","resolution":"720p","schemaVersion":1}`},
		{"keyframe", "image.generate", "image", "qwen-image-2.0-2026-03-03", `{"width":928,"height":1664}`},
		{"video", "video.image_to_video", metering.VideoUnit, "wan2.7-i2v-2026-04-25", `{"resolution":"720P"}`},
	} {
		capabilitySpec := catalogtest.ExecutionSpec(item.capability)
		if item.stage == "script" && len(metering.ScriptTierSpec) != 0 {
			item.spec = string(metering.ScriptTierSpec)
		}
		if item.stage == "video" && len(metering.VideoSpec) != 0 {
			capabilitySpec = metering.VideoSpec
		}
		tiers[item.stage], e = catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: item.capability, CapabilitySpec: capabilitySpec, Model: item.model, Unit: item.unit, TierSpec: json.RawMessage(item.spec), CapabilityPublished: true, Route: true, Price: true})
		if e != nil {
			t.Fatal(e)
		}
		if e = catalogtest.VerifyExecution(ctx, f.db, actor, tiers[item.stage]); e != nil {
			t.Fatal(e)
		}
	}
	plan := catalog.MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 1, MaxKeyframes: 1, ScriptTierID: tiers["script"].TierID, KeyframeTierID: tiers["keyframe"].TierID, VideoTierID: tiers["video"].TierID}
	if planChange != nil {
		planChange(&plan)
	}
	raw, _ := json.Marshal(plan)
	version := kernel.NewID()
	if _, e = f.db.Exec(`INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at,marketing_plan) SELECT $1,skill_id,version+1,workflow,display,inputs,confirmations,$2,$3,$4 FROM platform_skill_versions WHERE skill_id=$5 AND version=1`, version, actor, f.now(), raw, f.skillID); e != nil {
		t.Fatal(e)
	}
	for i, key := range []string{"script", "keyframe", "video"} {
		if _, e = f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) VALUES($1,$2,$3)`, version, tiers[key].CapabilityID, i); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = f.db.Exec(`UPDATE platform_skill_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, f.now(), version); e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`UPDATE platform_skills SET latest_version=2,published_version_id=$1,revision=revision+1 WHERE id=$2`, version, f.skillID); e != nil {
		t.Fatal(e)
	}
	sourceSession := f.session
	if len(requester) > 0 {
		sourceSession = requester[0](f)
	}
	sourceFixture := f
	sourceFixture.session = sourceSession
	d := sourceFixture.save(t, "m1-stage-input", "原始合成商品杯子", "0")
	if mutate != nil {
		full, e := f.creation.GetInput(ctx, sourceSession, f.wid, d.ID)
		if e != nil {
			t.Fatal(e)
		}
		content := *full.Content
		mutate(f, &content)
		d, e = f.creation.SaveInput(ctx, sourceSession, f.wid, d.ID, creation.InputWrite{ExpectedRevision: d.Revision, Mode: "guided", Content: content})
		if e != nil {
			t.Fatal(e)
		}
	}
	submit := f.service.SubmitMarketingInput
	if metering.LegacyQuantity {
		// Seed the original admission on the historical schema before upgrading it.
		submit = f.service.SubmitInput
	}
	admitted, e := submit(ctx, sourceSession, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: d.ID, Revision: d.Revision, Key: "m1-send"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.service.billing.Grant(ctx, f.session, f.wid, "m1-stage-grant", 1000); e != nil {
		t.Fatal(e)
	}
	if metering.SampleScopeFixture {
		if _, e := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID); !errors.Is(e, creation.ErrUnavailable) {
			t.Fatalf("inactive long sample could obtain a quote: %v", e)
		}
		f.service.sampleProductionReady = true
	}
	summary, e := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if e != nil {
		t.Fatal(e)
	}
	quote, e := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, summary.Digest, "m1-quote")
	if e != nil {
		t.Fatal(e)
	}
	if metering.SampleScopeFixture {
		f.service.sampleProductionReady = false
		if e := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.QuoteID, "m1-confirm-disabled"); !errors.Is(e, creation.ErrUnavailable) {
			t.Fatalf("inactive long sample could reserve credits: %v", e)
		}
		balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid)
		if err != nil || balance.Reserved != 0 {
			t.Fatalf("inactive long sample changed reservations: %+v, %v", balance, err)
		}
		f.service.sampleProductionReady = true
	}
	if e = f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.QuoteID, "m1-confirm"); e != nil {
		t.Fatal(e)
	}
	objects, e := filevault.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
	if e != nil {
		t.Fatal(e)
	}
	// Integration transactions and evidence persistence share a finite allowance;
	// caller cancellation, HTTP deadlines and leases retain their own bounds.
	cfg := M1GenerationConfig{Controls: m1ControlPolicy(), Models: map[string]M1ModelLimit{
		"script.generate":      {Model: "qwen-plus-2025-12-01", MaxRequestMicros: 200000},
		"image.generate":       {Model: "qwen-image-2.0-2026-03-03", MaxRequestMicros: 200000},
		"video.image_to_video": {Model: "wan2.7-i2v-2026-04-25", PerSecondMicros: 600000},
	}, WorkspaceID: f.wid, TaskID: admitted.VideoTaskID, Objects: objects, Validator: m1TestValidator{}, Clock: f.now, BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic-fixture-key", DatabaseTimeout: 5 * time.Second, ScriptTimeout: time.Minute, ImageTimeout: time.Minute, VideoWait: time.Minute, VideoPollInterval: time.Millisecond,
		Budget:  ai.ExecutionBudgetPolicy{Reference: kernel.NewID(), LimitMicros: 50000000, InitialMicros: 400542, MaxCalls: 8, InitialCalls: 3, AccountSlots: 1, Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing"},
		Capture: ai.CaptureConfig{Key: []byte(strings.Repeat("E", 32)), KeyID: "m1-stage-test", MaxBytes: 65536, RetainBytes: 65536, SegmentBytes: 16384, FailureTimeout: time.Second}}
	cfg.TrackTaskWaits = !metering.LegacyQuantity
	for _, line := range quote.Lines {
		bound := cfg.Models[line.CapabilityCode]
		bound.SpecDigest = m1SpecDigest(line.TierSpec)
		cfg.Models[line.CapabilityCode] = bound
	}
	return f, admitted, cfg
}
func m1ScriptResponse(t *testing.T) *http.Response {
	t.Helper()
	doc := storyboardContent()
	doc.Shots[0].ID = "shot-1"
	doc.DurationMs = "6000"
	doc.Shots[0].EndMs = "6000"
	return m1ScriptResponseForDocument(t, doc)
}

func m1ScriptResponseForDocument(t *testing.T, doc creation.StoryboardContent) *http.Response {
	t.Helper()
	raw, _ := json.Marshal(doc)
	body, _ := json.Marshal(map[string]any{"request_id": "synthetic-script-request", "output": map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": string(raw)}}}}, "usage": map[string]any{"input_tokens": 260, "output_tokens": 167, "total_tokens": 427}})
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}
}
func m1ScriptHandler(t *testing.T, f admissionFixture, cfg M1GenerationConfig, lease ...time.Duration) (WorkflowStageHandler, WorkflowExecutionBackend, WorkflowStageInput) {
	t.Helper()
	handlers, e := NewM1GenerationStages(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	var h WorkflowStageHandler
	for _, candidate := range handlers {
		if candidate.Route.Kind == "stage_start" {
			h = candidate
		}
	}
	if h.Execute == nil {
		t.Fatal("script stage missing")
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	duration := 30 * time.Second
	if len(lease) > 0 {
		duration = lease[0]
	}
	job, found, e := backend.Claim(context.Background(), identity.NewID(), []workflow.JobRoute{h.Route}, duration)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	input, e := backend.Load(context.Background(), job)
	if e != nil {
		t.Fatal(e)
	}
	return h, backend, input
}
func TestM1ScriptStagePersistsActualOutputAndReusesItAfterPublicationRollback(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		posts++
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "原始合成商品杯子") {
			t.Error("lost frozen request")
		}
		return m1ScriptResponse(t), nil
	})}
	h, backend, input := m1ScriptHandler(t, f, cfg)
	ctx := context.Background()
	result, e := h.Execute(ctx, input)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`CREATE FUNCTION test_stage_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test stage publication failure'; END $$; CREATE TRIGGER test_stage_fail BEFORE INSERT ON creation_stage_publications FOR EACH ROW EXECUTE FUNCTION test_stage_fail()`); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, input.Job, kernel.NewID(), result); e == nil {
		t.Fatal("publication failure committed")
	}
	if _, e = f.db.Exec(`DROP TRIGGER test_stage_fail ON creation_stage_publications`); e != nil {
		t.Fatal(e)
	}
	resumed, e := h.Execute(ctx, input)
	if e != nil {
		t.Fatal(e)
	}
	action := kernel.NewID()
	if e = backend.Complete(ctx, input.Job, action, resumed); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, input.Job, action, resumed); e != nil {
		t.Fatal(e)
	}
	var outputs, published, attempts int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_stage_outputs),(SELECT count(*) FROM creation_stage_publications),(SELECT count(*) FROM ai_attempts)`).Scan(&outputs, &published, &attempts); e != nil || outputs != 1 || published != 1 || attempts != 1 || posts != 1 {
		t.Fatal("duplicate generation/publication", outputs, published, attempts, posts, e)
	}
}
func TestM1ScriptUnknownStopsRepeatedExecutionBeforeAnotherPost(t *testing.T) {
	for _, responseLost := range []bool{true, false} {
		t.Run(map[bool]string{true: "lost_response", false: "missing_request_id"}[responseLost], func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			posts := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
				posts++
				if responseLost {
					return nil, io.ErrUnexpectedEOF
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"choices":[{"finish_reason":"stop","message":{"content":"{}"}}]}}`))}, nil
			})}
			h, _, input := m1ScriptHandler(t, f, cfg)
			for i := 0; i < 2; i++ {
				if result, e := h.Execute(context.Background(), input); e != nil || result.Deferral == nil || result.Deferral.Reason != "reconciling" {
					t.Fatal("uncertainty must defer without repeating", result, e)
				}
			}
			var state string
			var attempts, permits, reservations, outputs int
			if e := f.db.QueryRow(`SELECT (SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM creation_stage_outputs)`).Scan(&state, &attempts, &permits, &reservations, &outputs); e != nil || state != "unknown" || posts != 1 || attempts != 1 || permits != 1 || reservations != 1 || outputs != 0 {
				t.Fatal("unknown retried, released or published", state, posts, attempts, permits, reservations, outputs, e)
			}
		})
	}
}

func TestM1ScriptCachedArtifactRecoversAnInterruptedSuccessObservation(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
	h, backend, input := m1ScriptHandler(t, f, cfg)
	ctx := context.Background()
	if _, e := f.db.Exec(`CREATE FUNCTION test_observation_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.state='succeeded' THEN RAISE EXCEPTION 'test observation failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER test_observation_fail BEFORE INSERT ON ai_submission_observations FOR EACH ROW EXECUTE FUNCTION test_observation_fail()`); e != nil {
		t.Fatal(e)
	}
	if _, e := h.Execute(ctx, input); e == nil {
		t.Fatal("terminal observation failure hidden")
	}
	if _, e := f.db.Exec(`DROP TRIGGER test_observation_fail ON ai_submission_observations`); e != nil {
		t.Fatal(e)
	}
	result, e := h.Execute(ctx, input)
	if e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, input.Job, kernel.NewID(), result); e != nil {
		t.Fatal(e)
	}
	var state string
	if e = f.db.QueryRow(`SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1`).Scan(&state); e != nil || state != "succeeded" || posts != 1 {
		t.Fatal("cached success leaked account slot or repeated POST", state, posts, e)
	}
}

func TestM1KeyframeStageUsesValidatedImmutableFileAndReusesAfterRollback(t *testing.T) {
	imageID := os.Getenv("TEST_MEDIA_IMAGE")
	if imageID == "" {
		t.Skip("isolated image validator not configured")
	}
	f, _, cfg := m1GenerationFixture(t)
	cfg.Validator = filevault.DockerValidator{Image: imageID}
	var pngBytes bytes.Buffer
	if e := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 928, 1664))); e != nil {
		t.Fatal(e)
	}
	scriptPosts, imagePosts, gets := 0, 0, 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			gets++
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/png"}}, Body: io.NopCloser(bytes.NewReader(pngBytes.Bytes()))}, nil
		}
		if strings.Contains(r.URL.Path, "text-generation") {
			scriptPosts++
			return m1ScriptResponse(t), nil
		}
		imagePosts++
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"request_id":"synthetic-image-request","output":{"choices":[{"finish_reason":"stop","message":{"content":[{"image":"https://dashscope-test.oss-accelerate.aliyuncs.com/frame.png"}]}}]},"usage":{"image_count":1,"width":928,"height":1664}}`))}, nil
	})}
	h, backend, input := m1ScriptHandler(t, f, cfg)
	ctx := context.Background()
	result, e := h.Execute(ctx, input)
	if e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, input.Job, kernel.NewID(), result); e != nil {
		t.Fatal(e)
	}
	handlers, e := NewM1GenerationStages(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	var frame WorkflowStageHandler
	for _, h := range handlers {
		if h.Route.Kind == "keyframe" {
			frame = h
		}
	}
	if frame.Execute == nil {
		t.Fatal("keyframe stage not registered")
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{frame.Route}, 30*time.Second)
	if e != nil || !found {
		t.Fatal("actual preview DAG not installed", found, e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	generated, e := frame.Execute(ctx, in)
	if e != nil {
		t.Fatal(e)
	}
	// The attempt/reference proof and original immutable bytes survive an
	// actual material-registration failure in the result transaction.
	if _, e = f.db.Exec(`CREATE FUNCTION test_file_registration_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic file registration fault'; END $$; CREATE TRIGGER test_file_registration_fail BEFORE INSERT ON file_versions FOR EACH ROW EXECUTE FUNCTION test_file_registration_fail()`); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), generated); e == nil {
		t.Fatal("material registration failure committed")
	}
	if _, e = f.db.Exec(`DROP TRIGGER test_file_registration_fail ON file_versions`); e != nil {
		t.Fatal(e)
	}
	generated, e = frame.Execute(ctx, in)
	if e != nil {
		t.Fatal("original frame could not recover after registration failure", e)
	}
	if _, e = f.db.Exec(`CREATE FUNCTION test_frame_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test frame publish failure'; END $$; CREATE TRIGGER test_frame_fail BEFORE INSERT ON creation_stage_publications FOR EACH ROW EXECUTE FUNCTION test_frame_fail()`); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), generated); e == nil {
		t.Fatal("frame publish failure committed")
	}
	if _, e = f.db.Exec(`DROP TRIGGER test_frame_fail ON creation_stage_publications`); e != nil {
		t.Fatal(e)
	}
	generated, e = frame.Execute(ctx, in)
	if e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), generated); e != nil {
		t.Fatal(e)
	}
	var count, width, height int
	if e = f.db.QueryRow(`SELECT count(*),min((media->>'width')::integer),min((media->>'height')::integer) FROM file_versions WHERE state='ready'`).Scan(&count, &width, &height); e != nil || count != 1 || width != 928 || height != 1664 || imagePosts != 1 || scriptPosts != 1 || gets != 1 {
		t.Fatal("image duplicated or unvalidated", count, width, height, scriptPosts, imagePosts, gets, e)
	}
}

func TestM1ScriptStoresObservedUsageForOriginalAttempt(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		time.Sleep(3 * time.Millisecond)
		return m1ScriptResponse(t), nil
	})}
	h, _, input := m1ScriptHandler(t, f, cfg)
	if _, e := h.Execute(context.Background(), input); e != nil {
		t.Fatal(e)
	}
	var costs int
	if e := f.db.QueryRow(`SELECT count(*) FROM billing_cost_events WHERE source_id IN (SELECT id FROM ai_attempts WHERE job_id=$1)`, input.Job.JobID).Scan(&costs); e != nil || costs != 1 {
		t.Fatal("independent provider cost source missing", costs, e)
	}
	var in, out int64
	if e := f.db.QueryRow(`SELECT u.input_tokens,u.output_tokens FROM ai_native_usage u JOIN ai_attempts a ON a.workspace_id=u.workspace_id AND a.id=u.attempt_id WHERE a.job_id=$1`, input.Job.JobID).Scan(&in, &out); e != nil || in != 260 || out != 167 {
		t.Fatal("actual usage missing from original attempt", in, out, e)
	}
	var observedAt, recordedAt, transportFrom, transportBefore time.Time
	if e := f.db.QueryRow(`SELECT e.observed_at,e.recorded_at,e.transport_started_at,e.transport_finished_at
		FROM ai_attempt_evidence e JOIN ai_attempts a ON a.workspace_id=e.workspace_id AND a.id=e.attempt_id
		WHERE a.job_id=$1 AND e.direction='response'`, input.Job.JobID).Scan(&observedAt, &recordedAt, &transportFrom, &transportBefore); e != nil {
		t.Fatal(e)
	}
	if transportBefore.Sub(transportFrom) < 3*time.Millisecond || observedAt.IsZero() || recordedAt.IsZero() {
		t.Fatal("script did not persist the measured call and its registration time", observedAt, recordedAt, transportFrom, transportBefore)
	}
	early := recordedAt.Add(-time.Microsecond)
	if facts := readNativeProviderTiming(t, f, input.Job.RunID, early); len(facts) == 0 {
		t.Fatal("earlier cutoff lost the durable submission permit")
	} else if _, complete := ai.ReconstructProviderWait(facts, early); complete {
		t.Fatal("earlier cutoff used a response recorded later", facts)
	}
	captured := jobTimingClock(t, f)
	facts := readNativeProviderTiming(t, f, input.Job.RunID, captured)
	windows, complete := ai.ReconstructProviderWait(facts, captured)
	if providerFixtureClocksDisagree(facts) {
		if complete {
			t.Fatal("source reported a measurement despite conflicting worker and database clocks", windows)
		}
	} else if !complete || len(windows) != 1 || !windows[0].From.Equal(transportFrom) || !windows[0].Before.Equal(transportBefore) {
		t.Fatal("source failed to reproduce the measured synchronous call", windows, complete)
	}
}

func providerFixtureClocksDisagree(facts []ai.ProviderTimingFact) bool {
	preparations := make(map[string]time.Time)
	var permit time.Time
	for _, fact := range facts {
		if fact.SubmissionState == "submitting" {
			permit = fact.RecordedAt
		}
		if fact.TransportState == "prepared" {
			preparations[fact.CallID] = fact.RecordedAt
		}
	}
	for _, fact := range facts {
		if fact.Timing.IsZero() {
			continue
		}
		if fact.Timing.Before.After(fact.RecordedAt) || fact.Timing.From.Before(preparations[fact.CallID]) ||
			(fact.Direction == ai.EvidenceResponse && fact.Timing.From.Before(permit)) {
			return true
		}
	}
	return false
}

func readNativeProviderTiming(t *testing.T, f admissionFixture, runID string, cutoff time.Time) []ai.ProviderTimingFact {
	t.Helper()
	ctx := context.Background()
	var facts []ai.ProviderTimingFact
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		facts, err = aireadmodel.NewProviderTimingQueries(tx).ReadProviderTiming(ctx, []ai.CostReportRun{{WorkspaceID: f.wid, RunID: runID}}, cutoff, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return facts
}

func m1PreviewClient(t *testing.T) *http.Client {
	t.Helper()
	var imageBytes bytes.Buffer
	if e := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 928, 1664))); e != nil {
		t.Fatal(e)
	}
	return &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/png"}}, Body: io.NopCloser(bytes.NewReader(imageBytes.Bytes()))}, nil
		}
		if strings.Contains(r.URL.Path, "text-generation") {
			return m1ScriptResponse(t), nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"request_id":"synthetic-preview-image","output":{"choices":[{"finish_reason":"stop","message":{"content":[{"image":"https://dashscope-test.oss-accelerate.aliyuncs.com/frame.png"}]}}]},"usage":{"image_count":1,"width":928,"height":1664}}`))}, nil
	})}
}
func runM1Stage(t *testing.T, backend WorkflowExecutionBackend, handlers []WorkflowStageHandler, kind string) workflow.LeasedJob {
	t.Helper()
	var stage WorkflowStageHandler
	for _, h := range handlers {
		if h.Route.Kind == kind {
			stage = h
		}
	}
	if stage.Execute == nil {
		t.Fatal("stage not registered", kind)
	}
	ctx := context.Background()
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{stage.Route}, 30*time.Second)
	if e != nil || !found {
		t.Fatal("stage not ready", kind, found, e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		logM1StageLeaseFailure(t, backend, job)
		t.Fatal("stage load", kind, e)
	}
	out, e := stage.Execute(ctx, in)
	if e != nil {
		logM1StageLeaseFailure(t, backend, job)
		t.Fatal("stage execute", kind, e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), out); e != nil {
		logM1StageLeaseFailure(t, backend, job)
		t.Fatal("stage complete", kind, e)
	}
	return job
}
func TestM1PreviewConsumerSettlesOnceAndPreservesSubsequentMerchantEdits(t *testing.T) {
	mediaImage := os.Getenv("TEST_MEDIA_IMAGE")
	if mediaImage == "" {
		t.Skip("isolated decoder not configured")
	}
	f, admitted, cfg := m1GenerationFixture(t)
	cfg.Validator = filevault.DockerValidator{Image: mediaImage}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	cfg.Client = m1PreviewClient(t)
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	ctx := context.Background()
	readPreview := func() MarketingStagePreview {
		t.Helper()
		view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
		if err != nil || view.VideoTaskID != admitted.VideoTaskID {
			t.Fatalf("could not read exact original task preview: %+v, %v", view, err)
		}
		return view
	}
	if view := readPreview(); view.Status != "queued" || view.Script != nil || len(view.Keyframes) != 0 {
		t.Fatalf("fee confirmation appeared as completed output: %+v", view)
	}
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	partial := readPreview()
	if partial.Status != "running" || partial.Script == nil || partial.Script.Text == "" || len(partial.Keyframes) != 0 {
		t.Fatalf("partial preview did not expose only its published script: %+v", partial)
	}
	runM1Stage(t, backend, runtime.Handlers, "keyframe")
	for n := 0; n < 2; n++ {
		if e = runtime.Reconcile(ctx); e != nil {
			t.Fatal(e)
		}
	}
	doc, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil || doc.Confirmed || len(doc.Content.Shots) != 1 || doc.Content.Shots[0].KeyframeVersionID == nil {
		t.Fatal("actual editable preview missing", doc, e)
	}
	view := readPreview()
	if view.Status != "ready" || view.Script == nil || *view.Script != *partial.Script || len(view.Keyframes) != 1 ||
		view.Keyframes[0].FileVersionID != *doc.Content.Shots[0].KeyframeVersionID || view.Keyframes[0].ShotID != doc.Content.Shots[0].ID ||
		len(view.Keyframes[0].Digest) != 64 || view.Keyframes[0].ResultID == "" {
		t.Fatalf("ready preview lost its exact original artifacts: %+v", view)
	}
	frame := view.Keyframes[0]
	readFrame := func(project, outputID string) ([]byte, error) {
		return f.service.ReadMarketingPreviewKeyframe(ctx, f.session, f.wid, project, admitted.VideoTaskID, outputID)
	}
	for _, ref := range [][2]string{{kernel.NewID(), frame.OutputID}, {f.project, frame.FileVersionID}, {f.project, view.Script.OutputID}} {
		if raw, err := readFrame(ref[0], ref[1]); !errors.Is(err, identity.ErrNotFound) || len(raw) != 0 {
			t.Fatal("incorrect project or output located keyframe bytes", len(raw), err)
		}
	}
	raw, err := readFrame(f.project, frame.OutputID)
	sha := sha256.Sum256(raw)
	if err != nil || hex.EncodeToString(sha[:]) != frame.Digest {
		t.Fatal("preview did not return the exact published keyframe", len(raw), err)
	}
	if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatal("published keyframe did not decode", err)
	}
	var requirements int
	if e = f.db.QueryRow(`SELECT count(*) FROM project_license_requirements WHERE workspace_id=$1 AND project_id=$2 AND subject_type='file'`, f.wid, f.project).Scan(&requirements); e != nil || requirements != 1 {
		t.Fatal("generated preview missing discoverable license requirements", requirements, e)
	}
	var status string
	var settled, consumed int
	if e = f.db.QueryRow(`SELECT status FROM creation_video_tasks WHERE id=$1`, admitted.VideoTaskID).Scan(&status); e != nil || status != "awaiting_confirmation" {
		t.Fatal("preview outcome wrong", status, e)
	}
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_ledger WHERE kind='generation_settle'),(SELECT count(*) FROM creation_stage_consumptions)`).Scan(&settled, &consumed); e != nil || settled != 2 || consumed != 2 {
		t.Fatal("source consumption duplicated or not settled", settled, consumed, e)
	}
	usage, err := NewMerchantUsage(f.transactions, f.service.now).Read(ctx, f.session, f.wid, "", "", "", 25)
	if err != nil || usage.Summary.TaskCount != 1 {
		t.Fatalf("two settlements must count as one video task: %+v, %v", usage.Summary, err)
	}
	doc.Content.Script = "商家后续修订，不得被旧消费覆盖"
	edited, e := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content})
	if e != nil {
		t.Fatal(e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	current, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil || current.Revision != edited.Revision || current.Content.Script != "商家后续修订，不得被旧消费覆盖" {
		t.Fatal("consumer overwrote merchant edit", current, e)
	}
	if later := readPreview(); later.Script == nil || *later.Script != *view.Script || len(later.Keyframes) != 1 || later.Keyframes[0] != view.Keyframes[0] {
		t.Fatalf("reading after returning to edited project replaced generated output: %+v", later)
	}
	if after, err := readFrame(f.project, frame.OutputID); err != nil || !bytes.Equal(raw, after) {
		t.Fatal("project edits changed bytes returned by the original output", len(after), err)
	}
	license, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{
		SubjectType: "file", SubjectID: frame.FileVersionID, RightsBasis: "synthetic", Purpose: "marketing",
		Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-preview-keyframe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.assets.RevokeLicense(ctx, f.session, f.wid, license.ID); err != nil {
		t.Fatal(err)
	}
	var blocked *assets.LicenseBlockedError
	if raw, err := readFrame(f.project, frame.OutputID); !errors.As(err, &blocked) || len(raw) != 0 {
		t.Fatal("revoked frame bytes were not rejected", len(raw), err)
	}

	// The applicable M1 audio is a validated merchant upload tied to a saved revision.
	doc = prepareM1ProductionDocument(t, f)
	track := doc.Content.AudioTracks[0]
	readAudio := func(project, revision string) ([]byte, error) {
		return f.service.ReadStoryboardUploadedAudio(ctx, f.session, f.wid, project, revision, track.ID)
	}
	audio, err := readAudio(f.project, doc.Revision)
	if err != nil || len(audio) < 44 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		t.Fatal("saved uploaded audio did not return validated WAV bytes", len(audio), err)
	}
	var expectedSHA string
	if err = f.db.QueryRow(`SELECT sha256 FROM file_versions WHERE id=$1`, track.FileVersionID).Scan(&expectedSHA); err != nil {
		t.Fatal(err)
	}
	audioSHA := sha256.Sum256(audio)
	if expectedSHA != hex.EncodeToString(audioSHA[:]) {
		t.Fatal("saved audio returned a different file version")
	}
	if audio, err := readAudio(kernel.NewID(), doc.Revision); !errors.Is(err, identity.ErrNotFound) || len(audio) != 0 {
		t.Fatal("unrelated project read audio", len(audio), err)
	}
	doc.Content.AudioTracks = []creation.StoryboardAudio{}
	newDoc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{
		ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content,
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := readAudio(f.project, newDoc.Revision); !errors.Is(err, identity.ErrNotFound) || len(raw) != 0 {
		t.Fatal("new document revision without the track returned its bytes", len(raw), err)
	}
	if raw, err := readAudio(f.project, doc.Revision); err != nil || !bytes.Equal(raw, audio) {
		t.Fatal("audio read from the original saved revision changed", len(raw), err)
	}
	audioLicenses, err := f.service.assets.ListLicenses(ctx, f.session, f.wid, "file", track.FileVersionID)
	if err != nil || len(audioLicenses) != 1 {
		t.Fatal("expected one exact audio license", len(audioLicenses), err)
	}
	licenses := f.service.assets
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), workFileTestObjects{
		ObjectStore: cfg.Objects,
		beforePath: func() error {
			return licenses.RevokeLicense(ctx, f.session, f.wid, audioLicenses[0].ID)
		},
	}, cfg.Validator, f.now)
	if raw, err := readAudio(f.project, doc.Revision); !errors.As(err, &blocked) || len(raw) != 0 {
		t.Fatal("revoking the audio license during object I/O exposed the saved file", len(raw), err)
	}
	f.service.assets = licenses
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, newDoc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, newDoc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	approved, err := f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{
		ExpectedRevision: newDoc.Revision, ExpectedProjectRevision: newDoc.ProjectRevision,
	})
	if err != nil {
		t.Fatal(err)
	}
	input := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: approved.Revision,
		ExpectedProjectRevision: approved.ProjectRevision, Key: "published-preview-release"}
	quoted, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, input)
	if err != nil || quoted.AdditionalCredits != "0" || quoted.QuoteID != "" {
		t.Fatal("reviewed preview did not reuse its budget", quoted.AdditionalCredits, err)
	}
	released, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, input)
	if err != nil || released.Digest != approved.Digest {
		t.Fatal("release did not bind the approved edits", released.ID, err)
	}
	replayed, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, input)
	basis := replayed.PreviewBasis
	if err != nil || replayed.ID != released.ID || basis == nil || basis.RootJobID != view.rootJobID || basis.Cycle != view.cycle ||
		basis.Script != (workflow.StoryboardPreviewArtifact{OutputID: view.Script.OutputID, ResultID: view.Script.ResultID, Digest: view.Script.Digest}) ||
		len(basis.Keyframes) != 1 || basis.Keyframes[0] != (workflow.StoryboardPreviewArtifact{OutputID: frame.OutputID, ResultID: frame.ResultID, Digest: frame.Digest, FileVersionID: frame.FileVersionID}) {
		t.Fatal("production retry lost the exact original release basis", replayed.ID, basis, err)
	}
}

func completeSyntheticPreview(t *testing.T, f admissionFixture, task string, objects *filevault.LocalStore) {
	t.Helper()
	if objects == nil {
		var err error
		objects, err = filevault.NewLocalStore(filepath.Join(t.TempDir(), "preview-files"))
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := stagefixture.PublishMarketingPreview(ctx, f.transactions, objects, f.wid, f.project, task, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		_, err := f.service.ReconcileTaskOutcomeTx(ctx, tx, f.wid, task, TaskOutcomeTrigger{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestM1ModelChangeCannotReplaceOriginalVerifiedModelOrCostBound(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		posts++
		var body struct{ Model string }
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil || body.Model != "qwen-plus-2025-12-01" {
			t.Error("changed model used original cost bound", body.Model, e)
		}
		return m1ScriptResponse(t), nil
	})}
	actor, e := catalogtest.Admin(context.Background(), f.db, "expensive-model@example.test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = catalogtest.Publish(context.Background(), f.db, actor, catalogtest.Chain{Capability: "script.generate", Model: "qwen-higher-cost", RouteCode: "expensive", Unit: "request", CapabilityPublished: true, Route: true, Price: true}); e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`UPDATE platform_routes r SET status='disabled' FROM platform_route_versions rv JOIN platform_model_tier_assignments a ON a.id=rv.assignment_id WHERE rv.id=r.published_version_id AND a.model='qwen-plus-2025-12-01'`); e != nil {
		t.Fatal(e)
	}
	h, _, input := m1ScriptHandler(t, f, cfg)
	if _, e := h.Execute(context.Background(), input); e != nil || posts != 1 {
		t.Fatal("original verified model was replaced", posts, e)
	}
}

func TestM1MemberInputCanExecuteAfterOwnerConfirmsOriginalBudget(t *testing.T) {
	memberID := ""
	f, _, cfg := m1GenerationFixture(t, func(f admissionFixture) identity.Session {
		memberID = kernel.NewID()
		if _, e := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'m1-member@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, memberID, f.now(), f.session.UserID); e != nil {
			t.Fatal(e)
		}
		if _, e := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, memberID); e != nil {
			t.Fatal(e)
		}
		member, _, e := f.auth.Login(context.Background(), identity.Merchant, "m1-member@example.test", "input-admission-fixture-only", "", "m1-member")
		if e != nil {
			t.Fatal(e)
		}
		return member
	})
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { return m1ScriptResponse(t), nil })}
	h, backend, input := m1ScriptHandler(t, f, cfg)
	result, e := h.Execute(context.Background(), input)
	if e != nil {
		t.Fatal("valid owner-confirmed member request rejected", e)
	}
	if e = backend.Complete(context.Background(), input.Job, kernel.NewID(), result); e != nil {
		t.Fatal(e)
	}
	var creator string
	if e = f.db.QueryRow(`SELECT creator_id::text FROM creation_stage_outputs`).Scan(&creator); e != nil || creator != memberID {
		t.Fatal("input creator was forged", creator, e)
	}
}

func logM1StageLeaseFailure(t *testing.T, backend WorkflowExecutionBackend, j workflow.LeasedJob) {
	t.Helper()
	b, ok := backend.(*workflowExecutionBackend)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	e := b.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var status, run string
		var js, rs int
		var owner, fence bool
		var remaining sql.NullFloat64
		e := tx.QueryRowContext(ctx, `SELECT j.status,r.status,j.schema_version,r.schema_version,COALESCE(j.lease_owner::text,'')=$3,j.fence=$4,extract(epoch FROM (j.lease_until-clock_timestamp())) FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id WHERE j.workspace_id=$1 AND j.id=$2`, j.WorkspaceID, j.JobID, j.OwnerID, j.Fence).Scan(&status, &run, &js, &rs, &owner, &fence, &remaining)
		if e == nil {
			t.Logf("synthetic lease metadata: job=%s run=%s schemas=%d/%d ownerMatch=%t fenceMatch=%t remainingSeconds=%v", status, run, js, rs, owner, fence, remaining)
		}
		return e
	})
	if e != nil {
		t.Log("lease metadata diagnostic unavailable", e)
	}
}
