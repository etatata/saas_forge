package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Shared real preview, licensing and merchant-confirmation path for production
// and process-crash tests. No native video attempt or success is seeded.
func prepareM1ConfirmedVideo(t *testing.T, f admissionFixture, admitted creation.Admission, cfg M1GenerationConfig, backend WorkflowExecutionBackend, runtime *M1MarketingRuntime, split ...func(*creation.StoryboardContent)) {
	t.Helper()
	doc := prepareM1ProductionDocument(t, f, split...)
	if _, err := f.service.ReleaseStoryboardProduction(context.Background(), f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "actual-production"}); err != nil {
		t.Fatal(err)
	}
	runM1Stage(t, backend, runtime.Handlers, "storyboard_production")
}

func prepareM1ProductionDocument(t *testing.T, f admissionFixture, split ...func(*creation.StoryboardContent)) creation.StoryboardDocument {
	t.Helper()
	ctx := context.Background()
	doc, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: *doc.Content.Shots[0].KeyframeVersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-generated-frame"})
	if e != nil {
		t.Fatal(e)
	}
	var wav bytes.Buffer
	wav.WriteString("RIFF")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(36+6*16000*2))
	wav.WriteString("WAVEfmt ")
	for _, n := range []uint32{16} {
		_ = binary.Write(&wav, binary.LittleEndian, n)
	}
	_ = binary.Write(&wav, binary.LittleEndian, uint16(1))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(1))
	_ = binary.Write(&wav, binary.LittleEndian, uint32(16000))
	_ = binary.Write(&wav, binary.LittleEndian, uint32(32000))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(2))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(16))
	wav.WriteString("data")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(6*16000*2))
	wav.Write(make([]byte, 6*16000*2))
	audio := wav.Bytes()
	sum := sha256.Sum256(audio)
	upload, e := f.service.assets.Create(ctx, f.session, f.wid, assets.Input{Name: "synthetic-track.wav", ContentType: "audio/wav", ByteSize: int64(len(audio)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, "m1-track")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.assets.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(audio)); e != nil {
		t.Fatal(e)
	}
	upload, e = f.service.assets.Complete(ctx, f.session, f.wid, upload.ID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: upload.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-uploaded-audio"})
	if e != nil {
		t.Fatal(e)
	}
	doc.Content.AudioTracks = []creation.StoryboardAudio{{ID: "uploaded-track", FileVersionID: upload.VersionID, StartMs: "0", EndMs: "6000", OffsetMs: "0"}}
	if len(split) != 0 {
		split[0](&doc.Content)
	}
	doc, e = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content})
	if e != nil {
		t.Fatal(e)
	}
	check, e := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); e != nil {
		t.Fatal(e)
	}
	doc, e = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if e != nil {
		t.Fatal(e)
	}
	return doc
}

func TestM1ProductionPlanFreezesConfirmedTimelineAndCompositionSpec(t *testing.T) {
	content := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}, "CN")
	version := "00000000-0000-4000-8000-000000000001"
	content.Shots[0].KeyframeVersionID = &version
	digest, _ := creation.ValidateStoryboardContent(content)
	doc := creation.StoryboardDocument{Content: content, Digest: digest, Confirmed: true}
	lines := []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: "6", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}}
	plan, e := m1ProductionPlan(doc, lines)
	if e != nil || len(plan.Nodes) != 2 {
		t.Fatal(plan, e)
	}
	if plan.Nodes[0].Key != "video_0" || plan.Nodes[0].InputDigest != m1NodeInput(digest, "video", content.Shots[0].ID) || plan.Nodes[1].SpecDigest != media.CompositionSpecDigest(media.CompositionSpec{Width: 720, Height: 1280, FPS: 30, DurationMS: 6000}) || len(plan.Nodes[1].Parents) != 1 {
		t.Fatal("production source not frozen", plan)
	}
	content.Shots[0].EndMs = "16000"
	doc.Content = content
	if _, e = m1ProductionPlan(doc, lines); e == nil {
		t.Fatal("video duration escaped native and quoted bounds")
	}
}

func TestM1ConfirmedProductionRecoversOriginalVideoAndPublishesFinalComposition(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	f, admitted, cfg := m1GenerationFixture(t)
	cfg.Budget.InitialCalls = 4
	cfg.Validator = filevault.DockerValidator{Image: image}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image, Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	ctx := context.Background()
	raw, e := syntheticBlueVideo(t, image)
	if e != nil {
		t.Fatal(e)
	}
	preview := m1PreviewClient(t)
	posts, polls, imageCalls := 0, 0, 0
	retrievals := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.Contains(r.URL.Path, "video-synthesis"):
			posts++
			body = `{"request_id":"native-video-submit-request","output":{"task_id":"native-original-video-task","task_status":"PENDING"}}`
			if posts == 1 {
				<-r.Context().Done() // ordinary provider request timeout; worker context is still live
				return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		case strings.Contains(r.URL.Path, "/tasks/"):
			polls++
			if polls == 1 {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"native-original-video-task","task_status":"RUNNING"}}`))}, nil
			}
			if posts == 1 && polls == 2 {
				if _, e := f.db.Exec(`UPDATE platform_skills SET status='emergency_stopped' WHERE id=$1`, f.skillID); e != nil {
					t.Fatal(e)
				}
			}
			body = `{"output":{"task_id":"native-original-video-task","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/video.mp4"},"usage":{"duration":6,"input_video_duration":0,"output_video_duration":6,"video_count":1,"SR":720}}`
		case strings.HasSuffix(r.URL.Path, "video.mp4"):
			retrievals++
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			response, e := preview.Transport.RoundTrip(r)
			if e == nil && strings.Contains(r.URL.Path, "multimodal-generation") {
				imageCalls++
				raw, _ := io.ReadAll(response.Body)
				response.Body.Close()
				response.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(string(raw), "synthetic-preview-image", "synthetic-preview-image-"+strconv.Itoa(imageCalls))))
			}
			return response, e
		}
		if posts > 1 {
			body = strings.ReplaceAll(body, "native-original-video-task", "native-validation-video-task")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	runM1Stage(t, backend, runtime.Handlers, "keyframe")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	prepareM1ConfirmedVideo(t, f, admitted, cfg, backend, runtime)
	var video WorkflowStageHandler
	for _, h := range runtime.Handlers {
		if h.Route.Kind == "video" {
			video = h
		}
	}
	if video.Execute == nil {
		t.Fatal("video not registered")
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{video.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	normalVideo := video.Execute
	shortCfg := cfg
	shortCfg.VideoWait = 300 * time.Millisecond
	shortGenerator, e := newM1Generator(f.transactions, f.creation, f.service.assets, shortCfg)
	if e != nil {
		t.Fatal(e)
	}
	video.Execute = shortGenerator.video
	first, e := video.Execute(ctx, in)
	if e != nil || first.Deferral == nil || posts != 1 || polls != 0 {
		t.Fatal("contradictory acceptance must preserve the original task", posts, polls, e)
	}
	video.Execute = normalVideo
	if e = backend.(WorkflowDeferralBackend).Defer(ctx, in.Job, kernel.NewID(), *first.Deferral); e != nil {
		t.Fatal(e)
	}
	waitCutoff := jobTimingClock(t, f)
	var waitFrom time.Time
	var asyncFacts []ai.ProviderTimingFact
	for _, fact := range readNativeProviderTiming(t, f, job.RunID, waitCutoff) {
		if fact.JobID == job.JobID {
			asyncFacts = append(asyncFacts, fact)
			if fact.Timing.AsyncState == "pending" {
				waitFrom = fact.Timing.From
			}
		}
	}
	windows, measured := ai.ReconstructProviderWait(asyncFacts, waitCutoff)
	if waitFrom.IsZero() {
		t.Fatal("contradictory acceptance lost its recorded transport")
	}
	if providerFixtureClocksDisagree(asyncFacts) {
		if measured {
			t.Fatal("conflicting clocks produced an exact pending wait", windows)
		}
	} else if !measured || len(windows) != 2 || !windows[1].From.Equal(waitFrom) || !windows[1].Before.Equal(waitCutoff) {
		t.Fatal("contradictory acceptance lost the original unresolved wait", windows, measured)
	}
	oldJob := in.Job
	time.Sleep(cfg.Controls.BackoffMax)
	job, found, e = backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{video.Route}, time.Minute)
	if e != nil || !found || job.JobID != oldJob.JobID || job.Fence != oldJob.Fence+1 {
		t.Fatal("did not resume original video job", job, found, e)
	}
	if _, e = backend.Load(ctx, oldJob); e == nil {
		t.Fatal("old video owner retained input access")
	}
	in, e = backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	var submissionState, externalID string
	if e = f.db.QueryRow(`SELECT state,external_id FROM ai_submission_observations WHERE external_id='native-original-video-task' ORDER BY sequence DESC LIMIT 1`).Scan(&submissionState, &externalID); e != nil || submissionState != "unknown" || externalID != "native-original-video-task" {
		t.Fatal("uncertain acceptance became a terminal rejection", submissionState, externalID, e)
	}
	time.Sleep(cfg.Controls.BackoffMax)
	if result, e := video.Execute(ctx, in); e != nil || result.Deferral == nil || polls != 1 {
		t.Fatal("one running query must persist next check and release the handler", result, polls, e)
	}
	if _, e = f.db.Exec(`UPDATE platform_skills SET status='emergency_stopped' WHERE id=$1`, f.skillID); e != nil {
		t.Fatal(e)
	}
	if _, e = video.Execute(ctx, in); e == nil || posts != 1 || polls != 1 {
		t.Fatal("known task polled past emergency", posts, polls, e)
	}
	if _, e = f.db.Exec(`UPDATE platform_skills SET status='disabled' WHERE id=$1`, f.skillID); e != nil {
		t.Fatal(e)
	}
	time.Sleep(cfg.Controls.BackoffMax)
	if _, e = video.Execute(ctx, in); e == nil || posts != 1 || polls != 2 || retrievals != 0 {
		t.Fatal("retrieval passed a new emergency", posts, polls, retrievals, e)
	}
	if _, e = f.db.Exec(`UPDATE platform_skills SET status='active' WHERE id=$1`, f.skillID); e != nil {
		t.Fatal(e)
	}
	time.Sleep(cfg.Controls.BackoffMax)
	result, e := video.Execute(ctx, in)
	if e != nil {
		t.Fatal("known task recovery", e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), result); e != nil {
		t.Fatal(e)
	}
	terminalCutoff := jobTimingClock(t, f)
	asyncFacts = asyncFacts[:0]
	var firstTerminal time.Time
	for _, fact := range readNativeProviderTiming(t, f, job.RunID, terminalCutoff) {
		if fact.JobID == job.JobID {
			asyncFacts = append(asyncFacts, fact)
			if firstTerminal.IsZero() && fact.Direction == ai.EvidencePoll && fact.Timing.AsyncState == "terminal" {
				firstTerminal = fact.Timing.Before
			}
		}
	}
	windows, measured = ai.ReconstructProviderWait(asyncFacts, terminalCutoff)
	if firstTerminal.IsZero() {
		t.Fatal("the original attempt lost its verified terminal response")
	}
	if providerFixtureClocksDisagree(asyncFacts) {
		if measured {
			t.Fatal("conflicting clocks produced an exact closed wait", windows)
		}
	} else if !measured || len(windows) == 0 || !windows[len(windows)-1].From.Equal(waitFrom) ||
		!windows[len(windows)-1].Before.Equal(firstTerminal) {
		t.Fatal("later polls or artifact work extended the first verified terminal", windows, measured, firstTerminal)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	runM1Stage(t, backend, runtime.Handlers, "compose")
	for n := 0; n < 2; n++ {
		if e = runtime.Reconcile(ctx); e != nil {
			t.Fatal(e)
		}
	}
	var state string
	if e = f.db.QueryRow(`SELECT status FROM creation_video_tasks WHERE id=$1`, admitted.VideoTaskID).Scan(&state); e != nil || state != "succeeded" {
		t.Fatal("final task", state, e)
	}
	if posts != 1 || polls != 3 || retrievals != 1 {
		t.Fatal("recovery duplicated provider POST", posts, polls)
	}
	var attempts, speechLines int
	if e = f.db.QueryRow(`SELECT
		(SELECT count(*) FROM ai_attempts WHERE workspace_id=$1),
		(SELECT count(*) FROM billing_units u CROSS JOIN LATERAL jsonb_array_elements(u.quote_snapshot->'lines') line
		 WHERE u.workspace_id=$1 AND line->>'capabilityCode'='speech.synthesize')`, f.wid).Scan(&attempts, &speechLines); e != nil || attempts != 3 || speechLines != 0 {
		t.Fatal("uploaded audio changed the three AI attempts or created a speech charge", attempts, speechLines, e)
	}
	var frameVersion, frameDigest, bindings string
	if e = f.db.QueryRow(`SELECT file_version_id::text,digest FROM creation_stage_outputs WHERE kind='keyframe'`).Scan(&frameVersion, &frameDigest); e != nil {
		t.Fatal(e)
	}
	if e = f.db.QueryRow(`SELECT reference_bindings::text FROM ai_attempts WHERE capability_code='video.image_to_video' AND attempt_number=1`).Scan(&bindings); e != nil {
		t.Fatal(e)
	}
	var source []struct{ Role, VersionID, Digest, MediaKind string }
	if e = json.Unmarshal([]byte(bindings), &source); e != nil || len(source) != 1 || source[0].Role != "first_frame" || source[0].VersionID != frameVersion || source[0].Digest != frameDigest || source[0].MediaKind != "image" {
		t.Fatal("video not bound to exact confirmed first frame", source, e)
	}
	var unbound int
	if e = f.db.QueryRow(`SELECT count(*) FROM creation_stage_outputs o JOIN ai_attempts a ON a.id=o.attempt_id AND a.workspace_id=o.workspace_id WHERE o.input_digest<>a.input_digest OR a.reference_digest=''`).Scan(&unbound); e != nil || unbound != 0 {
		t.Fatal("stage artifact lost its original reference input proof", unbound, e)
	}
	var width, height, streams int
	if e = f.db.QueryRow(`SELECT (f.media->>'width')::integer,(f.media->>'height')::integer,(f.media->>'streams')::integer FROM work_version_outputs o JOIN file_versions f ON f.workspace_id=o.workspace_id AND f.id=o.file_version_id`).Scan(&width, &height, &streams); e != nil || width != 720 || height != 1280 || streams != 2 {
		t.Fatal("final actual geometry", width, height, e)
	}
	var beforeCredits int
	if e = f.db.QueryRow(`SELECT sum(charged) FROM billing_settlement_actions`).Scan(&beforeCredits); e != nil {
		t.Fatal(e)
	}
	// Operator validation must not reopen the settled reservation or replace the
	// existing task/work. Its image must pass an exact-file review before video.
	validator, e := NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = validator.Image(ctx); e == nil {
		t.Fatal("validation allowed before call amendment")
	}
	if e = validator.AmendBudget(ctx, kernel.NewID(), strings.Repeat("a", 64), 7); e != nil {
		t.Fatal(e)
	}
	cfg.Budget.MaxCalls = 9
	validator, e = NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = validator.Video(ctx); e == nil {
		t.Fatal("video allowed before image review")
	}
	imageResult, e := validator.Image(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if replay, e := validator.Image(ctx); e != nil || replay.AttemptID != imageResult.AttemptID || replay.SHA256 != imageResult.SHA256 {
		t.Fatal("image cache recovery", e)
	}
	if e = validator.Review(ctx, strings.Repeat("0", 64), strings.Repeat("a", 64), true); e == nil {
		t.Fatal("wrong SHA reviewed")
	}
	if e = validator.Review(ctx, imageResult.SHA256, strings.Repeat("a", 64), true); e != nil {
		t.Fatal(e)
	}
	videoResult, e := validator.Video(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if len(videoResult.Bytes) == 0 || posts != 2 {
		t.Fatal("validation video missing or duplicate", posts)
	}
	if e = f.db.QueryRow(`SELECT reference_bindings::text FROM ai_attempts WHERE capability_code='video.image_to_video' AND attempt_number=2`).Scan(&bindings); e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal([]byte(bindings), &source); e != nil || len(source) != 1 || source[0].VersionID != imageResult.AttemptID || source[0].Digest != imageResult.SHA256 {
		t.Fatal("validation video lost its reviewed exact frame", source, e)
	}
	composition, e := validator.Compose(ctx, *cfg.Composition)
	if e != nil || len(composition.Bytes) == 0 || composition.Width != 720 || composition.Height != 1280 {
		t.Fatal("verification composition", e)
	}
	var charged, outputs, works int
	if e = f.db.QueryRow(`SELECT (SELECT sum(charged) FROM billing_settlement_actions),(SELECT count(*) FROM work_version_outputs),(SELECT count(*) FROM work_versions)`).Scan(&charged, &outputs, &works); e != nil {
		t.Fatal(e)
	}
	if charged != beforeCredits || outputs != 1 || works != 1 {
		t.Fatal("validation replaced merchant work", outputs, works)
	}
	if replay, e := validator.Video(ctx); e != nil || posts != 2 || replay.AttemptID != videoResult.AttemptID {
		t.Fatal("repeat video resubmitted", e, posts)
	}
	var after int
	if e = f.db.QueryRow(`SELECT sum(charged) FROM billing_settlement_actions`).Scan(&after); e != nil || after != charged {
		t.Fatal("validation charged merchant", after, charged, e)
	}

}

func TestM1ProductionPlanCountsEveryNativeMinimumAndRounding(t *testing.T) {
	c := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 4, MaxKeyframes: 4}, "CN")
	v := "00000000-0000-4000-8000-000000000001"
	for n := range c.Shots {
		c.Shots[n].KeyframeVersionID = &v
	}
	digest, _ := creation.ValidateStoryboardContent(c)
	doc := creation.StoryboardDocument{Content: c, Digest: digest, Confirmed: true}
	lines := []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: "6", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}}
	if _, e := m1ProductionPlan(doc, lines); e == nil {
		t.Fatal("four minimum two-second requests escaped six-second quote")
	}
	if _, e := m1FrozenProductionPlan(doc, lines); e == nil {
		t.Fatal("old graph recovery lost its original per-shot minimum accounting")
	}
	lines[0].MaxQuantity = "8"
	if _, e := m1FrozenProductionPlan(doc, lines); e != nil {
		t.Fatal("old eight-second frozen coverage no longer verifies", e)
	}
	if _, e := m1ProductionPlan(doc, lines); e == nil {
		t.Fatal("old coverage authorized a new implicitly padded plan")
	}
}
