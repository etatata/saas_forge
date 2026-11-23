package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
)

func TestNativeTimelineWorkerSubmitsAndMetersExactNativeRequests(t *testing.T) {
	imageID := os.Getenv("TEST_MEDIA_IMAGE")
	if imageID == "" {
		t.Skip("isolated decoder required")
	}
	ctx := context.Background()
	profile := selectCompilerProfile(t)
	var productID, productionRevision string
	f, admitted, cfg := m1GenerationFixtureWithPlan(t, func(seed admissionFixture, input *creation.InputContent) {
		profile(seed, input)
		objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
		if err != nil {
			t.Fatal(err)
		}
		products := assets.New(AssetsConfig(seed.auth, seed.transactions, seed.creation), objects, m1TestValidator{}, seed.now)
		product, err := products.CreateProfile(ctx, seed.session, seed.wid, "product", "咖啡")
		if err != nil {
			t.Fatal(err)
		}
		version, err := products.CreateProfileVersion(ctx, seed.session, seed.wid, product.ID, []byte(`{"price":"10","currency":"CNY"}`))
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := products.SnapshotProfile(ctx, seed.session, seed.wid, seed.project, product.ID, version.ID)
		if err != nil {
			t.Fatal(err)
		}
		productID, productionRevision = product.ID, snapshot.ProjectRevision
	}, func(p *catalog.MarketingPlan) { p.MaxShots = 2; p.MaxKeyframes = 2 })
	cfg.Validator = filevault.DockerValidator{Image: imageID}
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: imageID, Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	refs := f.service.admissionReferences
	refs.DocumentAccess = StoryboardAlignmentAccess(f.creation, f.now)
	creationWithAlignment, err := creationstore.NewService(f.transactions, f.now, refs).WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(f.transactions, refs))
	if err != nil {
		t.Fatal(err)
	}
	f.creation = creationWithAlignment
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 928, 1664))); err != nil {
		t.Fatal(err)
	}
	frame := buf.Bytes()
	sum := sha256.Sum256(frame)
	u, err := f.service.assets.Create(ctx, f.session, f.wid, assets.Input{Name: "native-frame.png", ContentType: "image/png", ByteSize: int64(len(frame)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, "native-frame")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(frame)); err != nil {
		t.Fatal(err)
	}
	u, err = f.service.assets.Complete(ctx, f.session, f.wid, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: u.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:native-worker"}); err != nil {
		t.Fatal(err)
	}
	summary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	c, _, _ := nativeTimelineFixture(t, "6")
	p := summary.ProductionProfile
	c.ProductionProfile = &creation.StoryboardProfileReference{SkillVersionID: p.SkillVersionID, ProfileKey: p.Profile.Key, Digest: p.Digest}
	audioCtx, cancelAudio := context.WithTimeout(ctx, 20*time.Second)
	audio, err := exec.CommandContext(audioCtx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", "--tmpfs", "/tmp:rw,size=1048576", imageID, "sh", "-ec", `ffmpeg -v error -f lavfi -i 'aevalsrc=if(between(t\,1\,3)\,0.1*sin(2*PI*440*t)\,if(between(t\,4.5\,6)\,0.1*sin(2*PI*660*t)\,0)):s=16000:d=7' -c:a pcm_s16le /tmp/source.wav && cat /tmp/source.wav`).Output()
	cancelAudio()
	if err != nil {
		t.Fatal(err)
	}
	audioSum := sha256.Sum256(audio)
	sha := hex.EncodeToString(audioSum[:])
	track, err := f.service.assets.Create(ctx, f.session, f.wid, assets.Input{Name: "native-narration.wav", ContentType: "audio/wav", ByteSize: int64(len(audio)), SHA256: sha, RightsBasis: "synthetic"}, "native-narration")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.Put(ctx, f.session, f.wid, track.ID, bytes.NewReader(audio)); err != nil {
		t.Fatal(err)
	}
	track, err = f.service.assets.Complete(ctx, f.session, f.wid, track.ID)
	if err != nil {
		t.Fatal(err)
	}
	trackLicense, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: track.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:native-audio"})
	if err != nil {
		t.Fatal(err)
	}
	gain := 650
	c.AudioTracks = []creation.StoryboardAudio{{ID: "narration", FileVersionID: track.VersionID, FileSHA256: sha, Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "6000", OffsetMs: "500"}}
	c.Shots[0].Dialogue, c.Shots[1].Dialogue = "商品", "欢迎"
	for i := range c.Shots {
		v := u.VersionID
		c.Shots[i].KeyframeVersionID = &v
	}
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: productionRevision, Content: c})
	if err != nil {
		t.Fatal(err)
	}
	narration, err := f.creation.PreviewNarrationAlignment(ctx, f.session, f.wid, f.project, creation.NarrationAlignmentInput{
		ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, TrackID: "narration", Transcript: "商品欢迎", Method: "imported_timestamps",
		Sentences: []creation.NarrationSentence{{StartMs: "1000", EndMs: "3000", Text: "商品"}, {StartMs: "4500", EndMs: "6000", Text: "欢迎"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, narration)
	if err != nil {
		t.Fatal(err)
	}
	in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: productionRevision, Key: "native-worker"}
	candidate, err := f.service.PreviewNativeVideoPlan(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal(err)
	}
	doc.Content.NativeVideoPlan = &candidate.Plan
	doc, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: productionRevision, Content: doc.Content})
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, productionRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, productionRevision); err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: productionRevision})
	if err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevision = doc.Revision
	videos := map[int][]byte{}
	for _, seconds := range []int{3, 4} {
		genCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		data, err := exec.CommandContext(genCtx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", imageID, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=30", "-t", strconv.Itoa(seconds), "-an", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		videos[seconds] = data
	}
	posts := []int{}
	previewTransport, _ := m1WaitRecoveryPreviewTransport(t, 2)
	imagePosts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.Contains(r.URL.Path, "text-generation"):
			content := m1ScriptTemplate(summary.Plan, "CN")
			script, _ := json.Marshal(content)
			response, _ := json.Marshal(map[string]any{"request_id": "native-original-script", "output": map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": string(script)}}}}, "usage": map[string]any{"input_tokens": 260, "output_tokens": 167, "total_tokens": 427}})
			body = string(response)
		case strings.Contains(r.URL.Path, "video-synthesis"):
			var input struct {
				Parameters struct {
					Duration int `json:"duration"`
				} `json:"parameters"`
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			posts = append(posts, input.Parameters.Duration)
			body = `{"request_id":"native-submit-` + strconv.Itoa(input.Parameters.Duration) + `","output":{"task_id":"native-` + strconv.Itoa(input.Parameters.Duration) + `","task_status":"PENDING"}}`
		case strings.Contains(r.URL.Path, "/tasks/native-"):
			n := strings.TrimPrefix(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], "native-")
			body = `{"output":{"task_id":"native-` + n + `","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/` + n + `.mp4"},"usage":{"duration":` + n + `,"input_video_duration":0,"output_video_duration":` + n + `,"video_count":1,"SR":720}}`
		case strings.HasSuffix(r.URL.Path, ".mp4"):
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".mp4"))
			if err != nil || videos[n] == nil {
				t.Fatal("unexpected artifact", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(videos[n]))}, nil
		case strings.Contains(r.URL.Path, "multimodal-generation"):
			imagePosts++
			return previewTransport.RoundTrip(r)
		case strings.HasSuffix(r.URL.Path, "frame.png"):
			return previewTransport.RoundTrip(r)
		default:
			t.Fatalf("unexpected provider request: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	// Reference compilation inherits the real original script attempt. Do not
	// seed it or relax that prerequisite for the new video compiler.
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var keyframe WorkflowStageHandler
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind == "keyframe" {
			keyframe = handler
		}
	}
	lateJob, ok, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{keyframe.Route}, 2*time.Minute)
	if err != nil || !ok {
		t.Fatal("preview frame was not ready", err)
	}
	lateInput, err := backend.Load(ctx, lateJob)
	if err != nil {
		t.Fatal(err)
	}
	lateResult, err := keyframe.Execute(ctx, lateInput)
	if err != nil || lateResult.Status != "succeeded" || lateResult.Publish == nil {
		t.Fatal("controlled late preview result is not publishable", lateResult.Status, err)
	}
	beforePreview := nativeAdmissionFacts(t, f)
	if _, err = f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in); !errors.Is(err, ErrMarketingPreviewNotReady) {
		t.Fatal("native production priced an unpublished preview", err)
	}
	if _, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in); !errors.Is(err, ErrMarketingPreviewNotReady) {
		t.Fatal("native production accepted an unpublished preview", err)
	}
	if !reflect.DeepEqual(beforePreview, nativeAdmissionFacts(t, f)) {
		t.Fatal("partial preview rejection changed funding")
	}
	previewAction := kernel.NewID()
	if err = backend.Complete(ctx, lateJob, previewAction, lateResult); err != nil {
		t.Fatal(err)
	}
	runM1Stage(t, backend, runtime.Handlers, "keyframe")
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	quote, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal(err)
	}
	in.QuoteID = quote.QuoteID
	release, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, release.Revision)
	if err != nil || queued.ReleaseID != release.ID || queued.Status != "queued" || len(queued.Shots) != 2 || queued.Shots[0].State != "queued" || queued.Shots[0].FileVersionID != "" || len(queued.AudioTracks) != 1 || queued.AudioTracks[0].State != "source_ready" {
		t.Fatal("status invented queued output", queued, err)
	}
	runM1Stage(t, backend, runtime.Handlers, "storyboard_production")
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	runM1Stage(t, backend, runtime.Handlers, "video")
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`CREATE FUNCTION test_interrupt_delivery_consumption() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'TEST_DELIVERY_INTERRUPTED' USING ERRCODE='40001'; END; $$`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`CREATE TRIGGER test_interrupt_delivery_consumption BEFORE INSERT ON creation_stage_consumptions FOR EACH ROW EXECUTE FUNCTION test_interrupt_delivery_consumption()`); err != nil {
		t.Fatal(err)
	}
	taskBackend, err := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, admitted.VideoTaskID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := WithM1Reconciliation(taskBackend, runtime.Reconcile, runtime.SuspendedWait)
	runM1Stage(t, wrapped, runtime.Handlers, "video")
	// Ready DAG nodes may run in either order. Verify the exact request multiset
	// and the persisted shot-to-usage association, rather than queue order.
	sort.Ints(posts)
	if len(posts) != 2 || posts[0] != 3 || posts[1] != 4 {
		t.Fatal("worker changed explicit native durations", posts)
	}
	if _, found, err := wrapped.Claim(ctx, kernel.NewID(), []workflow.JobRoute{keyframe.Route}, time.Minute); found || err == nil || !strings.Contains(err.Error(), "TEST_DELIVERY_INTERRUPTED") {
		t.Fatal("accounting interruption allowed a provider job", found, err)
	}
	runM1Stage(t, wrapped, runtime.Handlers, "compose")
	pendingStatus, err := f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, release.Revision)
	if err != nil || pendingStatus.WorkVersionID == "" {
		t.Fatal("composition did not publish before accounting", pendingStatus, err)
	}
	ref, out := authorizeSyntheticWorkReview(t, f, pendingStatus.WorkVersionID)
	read := func() ([]byte, error) {
		return f.service.ReadWorkFile(ctx, f.session, f.wid, ref, media.WorkReviewPlayback)
	}
	assertProtection := func(state string) string {
		t.Helper()
		var id string
		var reservations int
		err := f.db.QueryRow(`SELECT p.id::text,count(DISTINCT a.reservation_id)
FROM billing_delivery_resource_bindings b
JOIN billing_pending_delivery_units p ON p.workspace_id=b.workspace_id AND p.id=b.protection_id
JOIN billing_pending_delivery_allocations a ON a.protection_id=p.id
WHERE b.workspace_id=$1 AND b.work_version_id=$2 AND p.state=$3 AND p.proof_id=p.original_action_id
GROUP BY p.id`, f.wid, ref.WorkVersionID, state).Scan(&id, &reservations)
		if err != nil || reservations != 2 {
			t.Fatal("file delivery lost the original proof or either reservation", state, reservations, err)
		}
		return id
	}
	unmodified := f.service.assets
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), workFileTestObjects{
		ObjectStore: cfg.Objects,
		beforePath:  func() error { return os.ErrNotExist },
	}, cfg.Validator, f.now)
	if raw, err := read(); err == nil || len(raw) != 0 {
		t.Fatal("unavailable storage produced a successful delivery", err)
	}
	f.service.assets = unmodified
	var premature int
	if err = f.db.QueryRow(`SELECT count(*) FROM billing_delivery_resource_bindings WHERE workspace_id=$1 AND work_version_id=$2`, f.wid, ref.WorkVersionID).Scan(&premature); err != nil || premature != 0 {
		t.Fatal("failed storage read created protection", premature, err)
	}
	assertWorkPackageAndMaterialGate(t, f, ref, cfg.Objects, cfg.Validator)
	assertWorkPackageOldFacts(t, f, ref, productID)
	protected := assertProtection("pending")
	if _, err = read(); err != nil || assertProtection("pending") != protected {
		t.Fatal("repeated read replaced active protection", err)
	}
	if err = runtime.Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "TEST_DELIVERY_INTERRUPTED") {
		t.Fatal("worker did not expose the injected accounting interruption", err)
	}
	if assertProtection("pending") != protected {
		t.Fatal("failed consumption did not roll back settlement")
	}
	if _, err = f.db.Exec(`DROP TRIGGER test_interrupt_delivery_consumption ON creation_stage_consumptions`); err != nil {
		t.Fatal(err)
	}
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if assertProtection("settled") != protected {
		t.Fatal("worker did not consume the exact protection")
	}
	// Composition is included processing. Successful output closes unused
	// estimates without waiting for a machine audit or creating a paid line.
	balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Reserved != 0 {
		t.Fatal("technical completion stranded unused reservations", balance, err)
	}
	before := nativeAdmissionFacts(t, f)
	if _, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{keyframe.Route}, time.Minute); err != nil || found || imagePosts != 2 {
		t.Fatal("completed preview gained additional work", found, imagePosts, err)
	}
	if err = backend.Complete(ctx, lateJob, previewAction, lateResult); err != nil {
		t.Fatal("original preview receipt did not replay after production", err)
	}
	if err = runtime.Reconcile(ctx); err != nil || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("terminal reconciliation changed financial facts on replay", err)
	}

	status, err := f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, release.Revision)
	if err != nil || status.ReleaseID != release.ID || status.Status != "succeeded" || status.Composition != "succeeded" || status.WorkVersionID == "" || len(status.Shots) != 2 || status.Shots[0].FileVersionID == "" || status.Shots[1].State != "succeeded" || status.Shots[1].NativeSeconds != 4 {
		t.Fatal("status lost exact graph and published files", status, err)
	}
	if len(status.AudioTracks) != 1 || status.AudioTracks[0].State != "included" || status.AudioTracks[0].FileVersionID != track.VersionID || status.AudioTracks[0].OffsetMS != "500" || status.AudioTracks[0].GainMilli == nil || *status.AudioTracks[0].GainMilli != gain || status.CaptionCount == nil || *status.CaptionCount != 2 {
		t.Fatal("status lost exact audio or independently adopted cues", status, err)
	}
	if _, err = f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, kernel.NewID(), admitted.VideoTaskID, release.Revision); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("status exposed a different project", err)
	}

	var rules, seconds, mappings int
	if err = f.db.QueryRow(`SELECT count(*) FILTER (WHERE compilation_rule='voice-timeline-v1'),coalesce(sum(u.video_seconds),0),count(*) FILTER (WHERE (o.item_key='shot-1' AND u.video_seconds=3) OR (o.item_key='shot-2' AND u.video_seconds=4)) FROM ai_attempts a JOIN ai_native_usage u ON u.attempt_id=a.id JOIN creation_stage_outputs o ON o.attempt_id=a.id WHERE a.workspace_id=$1`, f.wid).Scan(&rules, &seconds, &mappings); err != nil || rules != 2 || seconds != 7 || mappings != 2 {
		t.Fatal("attempt proof lost native quantities or shot mapping", rules, seconds, mappings, err)
	}
	inspectionAdmin := assertNativeWorkInspectionRecords(t, f, ref)
	assertNativeTimelinePlayback(t, f, imageID, ref)
	assertExactNativeWorkFileAccess(t, f, inspectionAdmin, cfg.Objects, cfg.Validator, ref, out, trackLicense.ID)
}

func assertNativeTimelinePlayback(t *testing.T, f admissionFixture, mediaImage string, ref WorkFileResource) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, media.WorkReviewPlayback)
	if err != nil {
		t.Fatal(err)
	}
	sha := sha256.Sum256(raw)
	if hex.EncodeToString(sha[:]) != ref.SHA256 {
		t.Fatal("playback bytes do not match the exact work version")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "playback.mp4"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	decode := func(args ...string) []byte {
		t.Helper()
		command := []string{"run", "--rm", "--pull=never", "--network=none", "--read-only", "-v", dir + ":/evidence:ro", mediaImage,
			"ffmpeg", "-v", "error", "-i", "/evidence/playback.mp4"}
		out, err := exec.CommandContext(ctx, "docker", append(command, args...)...).Output()
		if err != nil {
			t.Fatal("could not decode exact playback", err)
		}
		return out
	}
	const sampleRate = 16000
	pcm := decode("-map", "0:a:0", "-ac", "1", "-ar", "16000", "-f", "s16le", "pipe:1")
	if got := float64(len(pcm)) / (2 * sampleRate); got < 5.95 || got > 6.15 {
		t.Fatalf("decoded timeline duration was %.3fs", got)
	}
	checkAudio := func(startMS, endMS, pitch int) {
		t.Helper()
		segment := pcm[2*sampleRate*startMS/1000 : 2*sampleRate*endMS/1000]
		var squares, previous float64
		crossings := 0
		for i := 0; i < len(segment); i += 2 {
			level := float64(int16(binary.LittleEndian.Uint16(segment[i:]))) / 32768
			if i > 0 && previous < 0 && level >= 0 {
				crossings++
			}
			previous = level
			squares += level * level
		}
		rms := math.Sqrt(squares / float64(len(segment)/2))
		if pitch == 0 {
			if rms > 0.005 {
				t.Fatalf("silent interval %d–%d ms contained audio (RMS %.4f)", startMS, endMS, rms)
			}
			return
		}
		hz := float64(crossings) * 1000 / float64(endMS-startMS)
		if math.Abs(hz-float64(pitch)) > 8 || rms < 0.025 || rms > 0.065 {
			t.Fatalf("audio at %d–%d ms has %.1f Hz and RMS %.4f", startMS, endMS, hz, rms)
		}
	}
	checkAudio(260, 440, 0)
	checkAudio(590, 790, 440)
	checkAudio(2260, 2440, 440)
	checkAudio(2580, 2780, 0)
	checkAudio(3760, 3940, 0)
	checkAudio(4110, 4310, 660)
	checkAudio(5280, 5470, 660)
	checkAudio(5580, 5760, 0)

	// Both source clips are solid blue. Bright glyph pixels in the composed
	// video are therefore evidence of the burned subtitles themselves.
	frame := func(at string) ([]byte, int) {
		t.Helper()
		raw := decode("-ss", at, "-an", "-frames:v", "1", "-f", "image2pipe", "-c:v", "png", "pipe:1")
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal("could not decode timeline frame", at, err)
		}
		count, bounds := 0, img.Bounds()
		glyphs := make([]byte, 0, bounds.Dx()*bounds.Dy())
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				white := byte(0)
				if r > 45000 && g > 45000 && b > 45000 {
					white = 1
					count++
				}
				glyphs = append(glyphs, white)
			}
		}
		return glyphs, count
	}
	for _, between := range []string{"0.2", "3.0", "5.8"} {
		if _, bright := frame(between); bright > 8 {
			t.Fatalf("subtitle persisted outside its cue at %s sec (%d pixels)", between, bright)
		}
	}
	first, firstCount := frame("1.2")
	second, secondCount := frame("4.7")
	if firstCount < 50 || secondCount < 50 || bytes.Equal(first, second) {
		t.Fatalf("expected distinct burned subtitles in the actual output (%d, %d bright pixels)", firstCount, secondCount)
	}
}

func assertNativeWorkInspectionRecords(t *testing.T, f admissionFixture, ref WorkFileResource) identity.Session {
	t.Helper()
	ctx := context.Background()
	a := NewWorkAssessments(f.transactions, nil, WorkAssessmentConfig{ManualPolicyRef: WorkManualReviewPolicy, QualityPolicyRef: WorkQualityPolicy})
	admin := repairFreshAdmin(t, f)
	view, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, ref.ProjectID, ref.WorkVersionID)
	if err != nil || !view.PlaybackRequestable || len(view.Evidence) != 0 || view.QualityEvidence != nil || view.File == nil {
		t.Fatal("invalid initial evidence view", view, err)
	}
	if _, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, kernel.NewID(), ref.WorkVersionID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("inspection exposed a different project", err)
	}
	metadata, err := a.ReadAdminWorkReview(ctx, admin, f.wid, ref.WorkVersionID)
	if err != nil {
		t.Fatal(err)
	}
	step, err := strconv.ParseInt(metadata.QualityRevision, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	legacy := AdminWorkDecisionInput{File: *view.File, OutputResultID: view.OutputResultID, Stream: media.QualityStream, State: "passed", ReasonCode: "CONFIRMED_FACTS_MATCH", ExpectedRevision: metadata.QualityRevision, ActionID: kernel.NewID()}
	old, err := a.RecordAdminDecision(ctx, admin, f.wid, media.AssessmentInput{ActionID: legacy.ActionID, WorkVersionID: ref.WorkVersionID, FileID: view.File.FileID, FileVersionID: view.File.FileVersionID, FileSHA256: view.File.SHA256, Stream: legacy.Stream, State: legacy.State, ReasonCode: legacy.ReasonCode, EvidenceID: view.OutputResultID, ExpectedRevision: step})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := a.SubmitAdminWorkDecision(ctx, admin, f.wid, ref.WorkVersionID, legacy)
	if err != nil || replay.ID != old.ID {
		t.Fatal("pre-inspection decision could not recover its original receipt", replay, err)
	}
	checks := WorkInspectionChecks{Product: "passed", Captions: "passed", Sync: "passed", Composition: "passed", Sound: "defect", Style: "passed"}
	input := WorkInspectionRecordInput{File: *view.File, OutputResultID: view.OutputResultID, EndMS: view.DurationMS / 2, Checks: checks, ActionID: kernel.NewID()}
	prefix, err := a.RecordWorkInspection(ctx, admin, f.wid, ref.WorkVersionID, input)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := a.RecordWorkInspection(ctx, admin, f.wid, ref.WorkVersionID, input); err != nil || replay != prefix {
		t.Fatal("record replay changed evidence", err)
	}
	decision := AdminWorkDecisionInput{File: *view.File, OutputResultID: view.OutputResultID, Stream: media.QualityStream, State: "defect", ReasonCode: "AUDIO_VIDEO_MISMATCH", ExpectedRevision: replay.Revision, ActionID: kernel.NewID()}
	if _, err := a.SubmitAdminWorkDecision(ctx, admin, f.wid, ref.WorkVersionID, decision); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("profiled work allowed an unlinked quality decision", err)
	}
	decision.Inspection = &WorkInspectionReference{ID: prefix.ID, Digest: prefix.Digest}
	if _, err := a.SubmitAdminWorkDecision(ctx, admin, f.wid, ref.WorkVersionID, decision); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("prefix evidence was used for the full output", err)
	}
	input.EndMS, input.ActionID = view.DurationMS, kernel.NewID()
	full, err := a.RecordWorkInspection(ctx, admin, f.wid, ref.WorkVersionID, input)
	if err != nil {
		t.Fatal(err)
	}
	decision.Inspection = &WorkInspectionReference{ID: full.ID, Digest: full.Digest}
	if _, err := a.SubmitAdminWorkDecision(ctx, admin, f.wid, ref.WorkVersionID, decision); err != nil {
		t.Fatal(err)
	}
	view, err = f.service.ReadWorkInspections(ctx, f.session, f.wid, ref.ProjectID, ref.WorkVersionID)
	if err != nil || len(view.Evidence) != 2 || view.QualityEvidence == nil || *view.QualityEvidence != full || !view.PlaybackRequestable {
		t.Fatal("linked inspection view changed playback authorization or exact evidence", view, err)
	}
	return admin
}

type workFileTestObjects struct {
	filevault.ObjectStore
	beforePath func() error
}

func (s workFileTestObjects) Path(key string) (string, error) {
	if err := s.beforePath(); err != nil {
		return "", err
	}
	return s.ObjectStore.Path(key)
}

func authorizeSyntheticWorkReview(t *testing.T, f admissionFixture, workVersionID string) (media.WorkFileResource, filevault.ReadyFileVersion) {
	t.Helper()
	ctx := context.Background()
	var view media.WorkVersionView
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		view, err = media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, workVersionID)
		return err
	}); err != nil || view.Output == nil {
		t.Fatal("released work has no exact output", err)
	}
	out := view.Output.File
	ref := media.WorkFileResource{ProjectID: view.Version.ProjectID, TaskID: view.Version.TaskID, WorkVersionID: workVersionID, FileID: out.FileID, FileVersionID: out.VersionID, SHA256: out.SHA256}
	review, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, ref.ProjectID, workVersionID)
	if err != nil || review.WorkVersionID != workVersionID || review.TaskID != ref.TaskID ||
		review.File == nil || *review.File != (WorkReviewFile{FileID: ref.FileID, FileVersionID: ref.FileVersionID, SHA256: ref.SHA256}) ||
		review.Technical != "succeeded" || review.MachineReview != "unknown" || review.Quality != "unreviewed" ||
		review.Acceptance != "unaccepted" || review.PlaybackRequestable || review.DeliveryRequestable {
		t.Fatal("review metadata lost the exact output or independent restricted states", review, err)
	}
	if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("real technically complete product skipped unknown machine review", err)
	}
	inspection, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, ref.ProjectID, ref.WorkVersionID)
	if err != nil || inspection.File == nil || *inspection.File != *review.File || inspection.Window == nil ||
		!inspection.Window.Full || inspection.Window.EndMS != inspection.DurationMS || inspection.PlaybackRequestable || inspection.ProfileDigest == "" {
		t.Fatal("inspection did not honor the exact decoded short file and review gate", inspection, err)
	}
	if raw, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); !errors.Is(err, kernel.ErrForbidden) || len(raw) != 0 {
		t.Fatal("media reader returned unauthorized bytes", err)
	}
	// The current product configuration has no machine reviewer. Only this
	// isolated test registers a synthetic verifier for the positive branch.
	reviewer := NewWorkAssessments(f.transactions, f.service, WorkAssessmentConfig{
		ProducerRef: "synthetic-work-access",
		VerifyMachineReview: func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
			at, err := mediastore.New(tx).DBNow(ctx)
			return media.AssessmentEvidence{
				WorkVersionID: in.WorkVersionID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256,
				SpecDigest: target.Version.SpecDigest, Stream: in.Stream, State: in.State, EvidenceID: in.EvidenceID,
				EvidenceDigest: in.FileSHA256, PolicyRef: "synthetic-access-v1", OccurredAt: at,
			}, err
		},
	})
	if _, err := reviewer.RecordMachineReview(ctx, f.wid, media.AssessmentInput{ActionID: kernel.NewID(), WorkVersionID: workVersionID, FileID: out.FileID, FileVersionID: out.VersionID, FileSHA256: out.SHA256, Stream: media.MachineReviewStream, State: "passed", ReasonCode: "POLICY_CONFIRMED", EvidenceID: kernel.NewID()}); err != nil {
		t.Fatal(err)
	}
	review, err = f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, ref.ProjectID, workVersionID)
	if err != nil || !review.PlaybackRequestable || review.DeliveryRequestable || review.Acceptance != "unaccepted" {
		t.Fatal("passing the review axis changed delivery rights or acceptance", review, err)
	}
	return ref, out
}

func assertExactNativeWorkFileAccess(t *testing.T, f admissionFixture, admin identity.Session, objects filevault.ObjectStore, validator filevault.Validator, ref media.WorkFileResource, out filevault.ReadyFileVersion, sourceLicenseID string) {
	t.Helper()
	ctx := context.Background()
	if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); err != nil {
		t.Fatal("existing replica and original settled video proofs did not allow review", err)
	}
	raw, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, media.WorkReviewPlayback)
	digest := sha256.Sum256(raw)
	if err != nil || int64(len(raw)) != out.ByteSize || hex.EncodeToString(digest[:]) != ref.SHA256 {
		t.Fatal("authorized reader did not serve the exact local output", err)
	}
	foreign := ref
	foreign.FileVersionID = kernel.NewID()
	if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, foreign, media.WorkReviewPlayback); err == nil {
		t.Fatal("missing file version was replaced")
	}
	if raw, _, err := f.service.assets.Preview(ctx, f.session, f.wid, ref.FileID, ref.FileVersionID); err == nil || len(raw) != 0 {
		t.Fatal("generic material preview read a generated work", err)
	}
	wrongReplica := out
	wrongReplica.SHA256 = strings.Repeat("e", 64)
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		_, err := filevaultstore.NewReaderStore(tx).ExactLocalReplica(ctx, wrongReplica)
		return err
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("wrong storage replica digest passed exact file check", err)
	}
	// The previous inspection deliberately recorded a quality defect. Restore
	// an eligible fixture so the following reuse denial proves license revocation.
	assessments := NewWorkAssessments(f.transactions, nil, WorkAssessmentConfig{QualityPolicyRef: WorkQualityPolicy})
	state, err := assessments.ReadAdminWorkReview(ctx, admin, f.wid, ref.WorkVersionID)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := strconv.ParseInt(state.QualityRevision, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	view, err := f.service.ReadWorkVersion(ctx, f.session, f.wid, ref.ProjectID, ref.WorkVersionID)
	if err != nil || view.Output == nil {
		t.Fatalf("missing work output: %v", err)
	}
	if _, err = assessments.RecordAdminDecision(ctx, admin, f.wid, axesInput(view.Version, *view.Output, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", revision)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.SaveWorkMaterial(ctx, f.session, f.wid, ref, ""); err != nil {
		t.Fatalf("material fixture must start with valid source permission: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic restriction',restricted_by=(SELECT id FROM admin_users ORDER BY id LIMIT 1) WHERE id=$2`, f.now(), f.wid); err != nil {
		t.Fatal(err)
	}
	if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); err != nil {
		t.Fatal("generation restriction blocked already authorized review of existing work", err)
	}
	licenses := f.service.assets
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), workFileTestObjects{
		ObjectStore: objects,
		beforePath: func() error {
			return licenses.RevokeLicense(ctx, f.session, f.wid, sourceLicenseID)
		},
	}, validator, f.now)
	var blocked *assets.LicenseBlockedError
	if raw, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); !errors.As(err, &blocked) || len(raw) != 0 {
		t.Fatal("revocation during object read released bytes", err)
	}
	if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, ref, media.WorkReviewPlayback); !errors.As(err, &blocked) {
		t.Fatal("derived final work retained access after source license revocation", err)
	}
	if _, err := f.service.SaveWorkMaterial(ctx, f.session, f.wid, ref, ""); !errors.As(err, &blocked) {
		t.Fatal("saved material reference bypassed the revoked source license", err)
	}
}
