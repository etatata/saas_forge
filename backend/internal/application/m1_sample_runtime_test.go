package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/filevault/storage"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestM1RuntimePublishesOnlySamplePrefixBeforeContinuation(t *testing.T) {
	testM1SampleRuntime(t, 0, false)
}

func TestM1ExpiredSampleRemainderCompletesOriginalTask(t *testing.T) {
	testM1SampleRuntime(t, 1, false)
}

func TestM1ExpiredSampleRemainderCanRequoteOnlyUnfinishedShots(t *testing.T) {
	testM1SampleRuntime(t, 2, false)
}

func TestM1SampleContinuationRequotesAfterOriginalReleaseExpires(t *testing.T) {
	testM1SampleRuntime(t, 0, true)
}

// sampleSuffixReplica publishes a synthetic cloud-only location. The validated
// snapshot stays on disk for the later same-byte local replica registration.
type sampleSuffixReplica struct {
	filevault.ObjectStore
	snapshotKey string
}

func (*sampleSuffixReplica) Provider() string { return "r2" }

func (s *sampleSuffixReplica) Publish(ctx context.Context, key, _ string, _ int64, guard storage.WriteGuard) (storage.Location, error) {
	if err := guard(ctx); err != nil {
		return storage.Location{}, err
	}
	s.snapshotKey = key
	return storage.Location{Provider: s.Provider(), BackendID: "synthetic", Bucket: "synthetic", Region: "auto", Key: "synthetic/" + key}, nil
}

func testM1SampleRuntime(t *testing.T, expiredWaits int, repriceOriginal bool) {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	spec := json.RawMessage(`{"durationMs":"40000","aspectRatio":"9:16","resolution":"720p","schemaVersion":1}`)
	f, admission, cfg := m1GenerationFixtureWithMetering(t, func(f admissionFixture, input *creation.InputContent) {
		var version string
		if err := f.db.QueryRow(`SELECT published_version_id::text FROM platform_skills WHERE id=$1`, f.skillID).Scan(&version); err != nil {
			t.Fatal(err)
		}
		input.SkillVersionID = &version
	}, func(plan *catalog.MarketingPlan) {
		plan.SamplePolicy, plan.DurationMs, plan.MaxShots, plan.MaxKeyframes = catalog.SampleFirstV1, "40000", 4, 4
	}, m1MeteringFixture{VideoUnit: "second", ScriptTierSpec: spec, SampleScopeFixture: true})
	cfg.Validator = filevault.DockerValidator{Image: image}
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "sample"), Image: image,
		Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	cfg.Budget.MaxCalls = cfg.Budget.InitialCalls + 9
	if expiredWaits > 1 {
		cfg.Budget.MaxCalls++
	}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	script := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "40000", MaxShots: 4, MaxKeyframes: 4, AspectRatio: "9:16", Resolution: "720p"}, "CN")
	preview, _ := m1WaitRecoveryPreviewTransport(t, 4)
	raw, err := syntheticBlueVideoDuration(t, image, "10")
	if err != nil {
		t.Fatal(err)
	}
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		var response string
		switch {
		case strings.Contains(r.URL.Path, "text-generation"):
			return m1ScriptResponseForDocument(t, script), nil
		case strings.Contains(r.URL.Path, "video-synthesis"):
			posts++
			response = fmt.Sprintf(`{"request_id":"sample-runtime-submit-%d","output":{"task_id":"sample-runtime-video-%d","task_status":"PENDING"}}`, posts, posts)
		case strings.Contains(r.URL.Path, "/tasks/"):
			if expiredWaits > 1 && posts == 4 {
				response = `{"output":{"task_id":"sample-runtime-video-4","task_status":"FAILED","code":"SYNTHETIC_PROVIDER_FAILURE"}}`
			} else {
				response = fmt.Sprintf(`{"output":{"task_id":"sample-runtime-video-%d","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/sample-runtime.mp4"},"usage":{"duration":10,"input_video_duration":0,"output_video_duration":10,"video_count":1,"SR":720}}`, posts)
			}
		case strings.HasSuffix(r.URL.Path, "sample-runtime.mp4"):
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			return preview.RoundTrip(r)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	ctx := context.Background()
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	worker := WorkflowWorker{Backend: backend, Handlers: runtime.Handlers, Config: WorkflowWorkerConfig{
		PollInterval: time.Second, LeaseTTL: 30 * time.Second, HeartbeatInterval: 5 * time.Second, DatabaseTimeout: 4 * time.Second,
		JobTimeout: time.Minute, ShutdownTimeout: 5 * time.Second,
	}}
	runner, err := worker.runner()
	if err != nil {
		t.Fatal(err)
	}
	var beforeRecoveredVideo func(workflow.LeasedJob)
	run := func(kind string) workflow.LeasedJob {
		t.Helper()
		job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: kind}}, runner.config.LeaseTTL)
		if err != nil || !found {
			t.Fatal("stage is not claimable", kind, found, err)
		}
		if kind == workflow.TaskWaitRecoveryVideo && beforeRecoveredVideo != nil {
			beforeRecoveredVideo(job)
			beforeRecoveredVideo = nil
		}
		if err := runner.step(ctx, job); err != nil {
			logM1StageLeaseFailure(t, backend, job)
			t.Fatal("stage execution failed", kind, err)
		}
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		return job
	}
	run("stage_start")
	for range script.Shots {
		run("keyframe")
	}
	var suffixTrack string
	suffixReplica := &sampleSuffixReplica{ObjectStore: cfg.Objects}
	suffixLibrary := assets.New(AssetsConfig(f.auth, f.transactions, f.creation), suffixReplica, cfg.Validator, f.now)
	doc := prepareM1ProductionDocument(t, f, func(content *creation.StoryboardContent) {
		for i := range content.Shots {
			content.Shots[i].KeyframeVersionID = content.Shots[0].KeyframeVersionID
		}
		content.AudioTracks[0].StartMs, content.AudioTracks[0].EndMs = "18000", "24000"
		var reader filevault.ReadHandle
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var err error
			reader, err = filevaultstore.NewReaderStore(tx).LocalReader(ctx, cfg.Objects, f.wid, content.AudioTracks[0].FileVersionID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		audio, err := reader.Read()
		if err != nil {
			t.Fatal(err)
		}
		out, _ := uploadSampleContinuationFile(t, ctx, f, suffixLibrary, "suffix-narration.wav", "audio/wav", audio)
		if out.State != "ready" || suffixReplica.snapshotKey == "" {
			t.Fatal("suffix narration has no verified snapshot", out.State)
		}
		suffixTrack = out.VersionID
		content.AudioTracks = append(content.AudioTracks, creation.StoryboardAudio{ID: "suffix-narration", FileVersionID: suffixTrack, StartMs: "24000", EndMs: "30000", OffsetMs: "0"})
	})
	task := admission.VideoTaskID
	release, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{
		VideoTaskID: task, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "runtime-sample-release"})
	if err != nil || !release.Production.IsSample() || release.Production.FirstEndMS != 20000 {
		t.Fatal("invalid frozen sample release", release.Production, err)
	}
	// Later narration still has an exact ready replica and license, but this
	// sample worker can read only local replicas of its own inputs.
	var cloudOnly bool
	if err := f.db.QueryRow(`SELECT count(*)=1 AND COALESCE(bool_and(provider='r2'),false)
 FROM file_replicas WHERE workspace_id=$1 AND version_id=$2`, f.wid, suffixTrack).Scan(&cloudOnly); err != nil || !cloudOnly {
		t.Fatal("suffix narration must start with only its synthetic cloud location", err)
	}
	run("storyboard_production")
	for range 2 {
		run("video")
	}
	compose := run("compose")
	if _, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute); err != nil || found {
		t.Fatal("remaining video became claimable before continuation", found, err)
	}
	var rawManifest []byte
	var version, outputKey, status, reservation, technical string
	var metered, closed, waits, final int
	err = f.db.QueryRow(`SELECT v.id::text,v.node_key,t.status,r.status,a.state,b.manifest,
 (SELECT COALESCE(sum((s.document->>'MeteredQuantity')::int),0) FROM billing_settlement_actions s
  WHERE s.workspace_id=v.workspace_id AND s.unit_id=$4 AND s.line_key IN
   (SELECT l->>'key' FROM billing_units u CROSS JOIN LATERAL jsonb_array_elements(u.quote_snapshot->'lines') l
    WHERE u.workspace_id=v.workspace_id AND u.id=$4 AND l->>'capabilityCode'='video.image_to_video') AND s.kind='complete'),
 (SELECT count(*) FROM billing_settlement_actions s WHERE s.workspace_id=v.workspace_id AND s.unit_id=$4 AND s.kind='close'),
 (SELECT count(*) FROM creation_task_waits w WHERE w.workspace_id=v.workspace_id AND w.video_task_id=t.id AND w.kind='sample'),
 (SELECT count(*) FROM creation_task_final_outputs x WHERE x.workspace_id=v.workspace_id AND x.scope_id=t.execution_scope_id)
 FROM work_versions v JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
 JOIN work_version_assessment_events a ON a.workspace_id=v.workspace_id AND a.technical_result_id=o.result_id
 JOIN media_composition_bindings b ON b.workspace_id=v.workspace_id AND b.work_version_id=v.id
 JOIN creation_video_tasks t ON t.workspace_id=v.workspace_id AND t.id=v.video_task_id
 JOIN billing_reservations r ON r.workspace_id=v.workspace_id AND r.billing_unit_id=$4 AND r.kind='generation'
 WHERE v.workspace_id=$1 AND t.id=$2 AND o.job_id=$3`, f.wid, task, compose.JobID, release.Production.UnitID).Scan(&version, &outputKey, &status, &reservation, &technical, &rawManifest, &metered, &closed, &waits, &final)
	if err != nil || outputKey != workflow.SampleComposeNode || status != "running" || reservation != "open" || technical != "succeeded" || metered != 20 || closed != 0 || waits != 1 || final != 0 || posts != 2 {
		t.Fatal("sample did not publish and settle only its prefix", outputKey, status, reservation, technical, metered, closed, waits, final, posts, err)
	}
	var manifest media.CompositionManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil || manifest.Output.DurationMS != 20000 || len(manifest.Shots) != 2 ||
		len(manifest.Tracks) != 1 || manifest.Tracks[0].AtMS != 18000 || manifest.Tracks[0].DurationMS != 2000 || len(manifest.Captions) != 2 {
		t.Fatal("sample manifest left the approved preview interval", manifest.Output, len(manifest.Shots), manifest.Tracks, len(manifest.Captions), err)
	}
	inspection, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, f.project, version)
	if err != nil || inspection.Window == nil || inspection.Window.StartMS != 0 || inspection.Window.EndMS != 20000 {
		t.Fatal("worker sample did not expose its exact inspection range", inspection, err)
	}
	list, err := f.service.ListWorkReviews(ctx, f.session, f.wid, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].Review != nil {
		t.Fatal("sample replaced the missing default full film", list, err)
	}
	if sample := list.Items[0].Sample; sample == nil || sample.WorkVersionID != version || sample.DeliveryRequestable ||
		sample.SampleCoverage == nil || *sample.SampleCoverage != (WorkSampleCoverage{EndMS: 20000, DurationMS: 40000}) {
		t.Fatal("works list did not expose the separate frozen sample range", sample)
	}
	readStatus := func() StoryboardProductionStatus {
		t.Helper()
		status, err := f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, task, doc.Revision)
		if err != nil || len(status.Shots) != 4 {
			t.Fatal("merchant could not read the original production status", status, err)
		}
		return status
	}
	if status := readStatus(); status.Cycle != "1" || status.Status != "running" || status.WorkVersionID != "" || status.Shots[0].FileVersionID != manifest.Shots[0].File.VersionID || status.Shots[2].State != "queued" {
		t.Fatal("merchant status mixed the sample and its full-film output", status)
	}
	var sample media.WorkVersion
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, version)
		sample = view.Version
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out := readWorkOutput(t, f, version)
	input := SampleContinuationInput{TaskID: task, File: WorkReviewFile{FileID: out.File.FileID, FileVersionID: out.File.VersionID, SHA256: out.File.SHA256},
		StoryboardRevision: doc.Revision, ProjectRevision: doc.ProjectRevision, StoryboardDigest: doc.Digest, ActionID: kernel.NewID()}
	if _, err := f.service.ContinueSampleProduction(ctx, f.session, f.wid, f.project, version, input); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("unreviewed sample authorized work", err)
	}
	if _, err := NewWorkAssessments(f.transactions, f.service, axesConfig()).RecordMachineReview(ctx, f.wid, axesInput(sample, out, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at)
 SELECT $3,workspace_id,version_id,'local-development',$4,sha256,byte_size,'ready',clock_timestamp() FROM file_replicas WHERE workspace_id=$1 AND version_id=$2 AND provider='r2'`, f.wid, suffixTrack, kernel.NewID(), suffixReplica.snapshotKey); err != nil {
		t.Fatal(err)
	}
	if expiredWaits > 0 {
		beforeRecoveredVideo = func(job workflow.LeasedJob) {
			assessments := NewWorkAssessments(f.transactions, f.service, axesConfig())
			if _, err := assessments.RecordMachineReview(ctx, f.wid, axesInput(sample, out, media.MachineReviewStream, "rejected", "POLICY_REJECTED", 1)); err != nil {
				t.Fatal(err)
			}
			input, err := backend.Load(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			route := workflow.JobRoute{WorkflowType: job.WorkflowType, Kind: job.Kind}
			result, err := runner.handlers[route].Execute(ctx, input)
			if err != nil || result.Deferral == nil || result.Deferral.Reason != "reconciling" || posts != 2 {
				t.Fatal("a revoked sample review did not suspend funded video generation", posts, result.Status, err)
			}
			if _, err := assessments.RecordMachineReview(ctx, f.wid, axesInput(sample, out, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 2)); err != nil {
				t.Fatal(err)
			}
		}
		completeM1ExpiredSample(t, f, release, doc, manifest, run, expiredWaits > 1)
		if posts != 3+expiredWaits {
			t.Fatal("recovered sample regenerated a completed shot", posts)
		}
		return
	}
	approved, err := f.service.ContinueSampleProduction(ctx, f.session, f.wid, f.project, version, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if status := readStatus(); status.Cycle != "2" || status.WorkVersionID != "" || status.Shots[0].FileVersionID != manifest.Shots[0].File.VersionID || status.Shots[2].FileVersionID != "" {
		t.Fatal("merchant status lost its prefix during suffix execution", status)
	}
	var oldSampleEvent string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE workspace_id=$1 AND job_id=$2 AND kind='job_result'`, f.wid, compose.JobID).Scan(&oldSampleEvent); err != nil {
		t.Fatal(err)
	}
	if current := reconcileTask(t, f, task, TaskOutcomeTrigger{Kind: "job_result", ID: oldSampleEvent}); current.ScopeID != release.JobID || current.Cycle != 2 || current.Status != "running" {
		t.Fatal("late sample event changed the continuation stage", current)
	}
	var disposition string
	if err := f.db.QueryRow(`SELECT outcome FROM creation_task_outcome_inbox WHERE workspace_id=$1 AND source_id=$2`, f.wid, oldSampleEvent).Scan(&disposition); err != nil || disposition != "stale" {
		t.Fatal("old sample job result was not classified as stale", disposition, err)
	}
	firstSuffix := run("video")
	failed, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("approved suffix was not claimable", found, err)
	}
	if err := backend.Complete(ctx, failed, kernel.NewID(), WorkflowStageResult{Status: "failed", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	failedStatus := readStatus()
	if status := failedStatus; status.Cycle != "2" || status.Status != "failed" || status.Shots[0].FileVersionID != manifest.Shots[0].File.VersionID {
		t.Fatal("failed suffix lost the published sample clips", status)
	}
	completedSuffix := 2
	if failedStatus.Shots[completedSuffix].FileVersionID == "" {
		completedSuffix = 3
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND kind='recovery' AND cycle=2`, f.wid, task).Scan(&waits); err != nil || waits != 1 {
		t.Fatal("partial suffix failure did not enter recovery waiting", waits, err)
	}
	if !repriceOriginal {
		assertM1SuffixResultReplay(t, f, task, approved.GraphID, firstSuffix.JobID, failed.JobID)
	}

	recovery := DAGRecoveryInput{GraphID: approved.GraphID, SourceCycle: 1, ActionID: kernel.NewID()}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, recovery,
		func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same-unit recovery could schedule an already completed suffix shot", err)
	}
	reuse := func(ctx context.Context, tx *sql.Tx, candidate workflow.DAGReuseCandidate) (bool, error) {
		output, found, err := creationstore.New(tx, creationstore.References{}).FindPublishedStageOutput(ctx, f.wid, candidate.Checkpoint.ResultID)
		return err == nil && found && candidate.JobID == firstSuffix.JobID && output.Digest == candidate.Checkpoint.OutputDigest &&
			output.FileVersionID == failedStatus.Shots[completedSuffix].FileVersionID, err
	}
	setReservationStatus := func(state string) {
		t.Helper()
		if _, err := f.db.Exec(`UPDATE billing_reservations SET status=$1 WHERE workspace_id=$2 AND billing_unit_id=$3 AND kind='generation'`, state, f.wid, release.Production.UnitID); err != nil {
			t.Fatal(err)
		}
	}
	setReservationStatus("released")
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, recovery, reuse); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("closed funding authorized a new suffix recovery", err)
	}
	setReservationStatus("open")
	receipt, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, recovery, reuse)
	if err != nil {
		t.Fatal("unexpired suffix could not recover on its existing authority", err)
	}
	setReservationStatus("released")
	if replay, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, recovery, reuse); err != nil || replay != receipt {
		t.Fatal("closed funding hid the recorded recovery receipt", replay, err)
	}
	setReservationStatus("open")
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if repriceOriginal {
		failedAgain, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
		if err != nil || !found || failedAgain.JobID == failed.JobID {
			t.Fatal("new physical cycle did not preserve its distinct unfinished job", found, err)
		}
		if err := backend.Complete(ctx, failedAgain, kernel.NewID(), WorkflowStageResult{Status: "failed", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}); err != nil {
			t.Fatal(err)
		}
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if state := readStatus(); state.Cycle != "3" || state.Status != "failed" || state.Shots[completedSuffix].FileVersionID != failedStatus.Shots[completedSuffix].FileVersionID {
			t.Fatal("original task lost its logical cycle or retained suffix", state)
		}
		event, revision := expireM1CurrentRecoveryWait(t, f, task)
		_, next := confirmM1WaitRemainderWithKey(t, f, task, event, revision, "original-sample-continuation-remaining", "10")
		if next.TaskID != task || next.UnitID == release.Production.UnitID {
			t.Fatal("original continuation did not renew the same task with separate funding", next)
		}
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			command, err := workflowstore.New(tx).ReadTaskWaitRecoveryCommand(ctx, f.wid, next.RunID, next.RootJobID)
			if err != nil {
				return err
			}
			terms, err := command.Terms()
			if err != nil {
				return err
			}
			if terms.OriginalScopeID != release.JobID || terms.OriginalCycle != 3 || terms.Source.GraphID != approved.GraphID || terms.Source.Cycle != 2 {
				return fmt.Errorf("wrong original task or continuation cycle: %s %d %s %d", terms.OriginalScopeID, terms.OriginalCycle, terms.Source.GraphID, terms.Source.Cycle)
			}
			var exact, wrongShot, missingSample bool
			if err := tx.QueryRowContext(ctx, `SELECT workflow_task_wait_sample_demand_matches($1::jsonb),
 workflow_task_wait_sample_demand_matches(jsonb_set($1::jsonb,'{demand,nodes,0,itemKey}','"wrong-shot"'::jsonb)),
 workflow_task_wait_sample_demand_matches($1::jsonb #- '{storyboard,sample}')`, string(command.QuoteScope)).Scan(&exact, &wrongShot, &missingSample); err != nil {
				return err
			}
			if !exact || wrongShot || missingSample {
				return fmt.Errorf("sample demand accepted invalid shot or proof: %t %t %t", exact, wrongShot, missingSample)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		run(workflow.TaskWaitRecoveryKind)
		run(workflow.TaskWaitRecoveryVideo)
		final := run(workflow.TaskWaitRecoveryCompose)
		result := readStatus()
		if posts != 4 || result.Status != "succeeded" || result.WorkVersionID == "" || result.Shots[0].FileVersionID != manifest.Shots[0].File.VersionID ||
			result.Shots[completedSuffix].FileVersionID != failedStatus.Shots[completedSuffix].FileVersionID {
			t.Fatal("renewed continuation lost its earlier work or repeated a successful request", posts, result)
		}
		var oldSeconds, newSeconds int
		if err := f.db.QueryRow(`SELECT COALESCE(sum((document->>'MeteredQuantity')::int) FILTER(WHERE unit_id=$2),0),
 COALESCE(sum((document->>'MeteredQuantity')::int) FILTER(WHERE unit_id=$3),0)
 FROM billing_settlement_actions WHERE workspace_id=$1 AND line_key='video' AND kind='complete'`, f.wid, release.Production.UnitID, next.UnitID).Scan(&oldSeconds, &newSeconds); err != nil || oldSeconds != 30 || newSeconds != 10 {
			t.Fatal("renewed continuation rewrote settled usage or charged more than the remainder", oldSeconds, newSeconds, err)
		}
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, result.WorkVersionID)
			if err != nil || view.Output == nil || view.Output.JobID != final.JobID {
				return errors.Join(kernel.ErrConflict, err)
			}
			return f.service.authorizeWorkFunding(ctx, tx, creationstore.New(tx, creationstore.References{}), view.Version, *view.Output, true)
		}); err != nil {
			t.Fatal("renewed work could not prove the split delivery funding", err)
		}
		return
	}
	suffixJob := run("video")
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		origin, err := jobs.ControlJobScope(ctx, f.wid, suffixJob.JobID)
		if err != nil {
			return err
		}
		cycle, err := jobs.ScopeCurrentCycle(ctx, f.wid, release.JobID)
		if err != nil {
			return err
		}
		if origin.RootJobID != release.JobID || origin.GraphID != approved.GraphID || origin.Cycle != cycle || cycle != 3 {
			return fmt.Errorf("suffix control lost its original scope: %+v, %d", origin, cycle)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	finalJob := run("compose")
	var fullID string
	var fullManifest []byte
	if err := f.db.QueryRow(`SELECT t.status,v.id::text,b.manifest,
 (SELECT COALESCE(sum((s.document->>'MeteredQuantity')::int),0) FROM billing_settlement_actions s WHERE s.workspace_id=v.workspace_id AND s.unit_id=$5 AND s.line_key='video' AND s.kind='complete')
 FROM creation_video_tasks t JOIN creation_task_final_outputs x ON x.workspace_id=t.workspace_id AND x.scope_id=t.execution_scope_id
 JOIN work_versions v ON v.workspace_id=x.workspace_id AND v.id=x.work_version_id
 JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
 JOIN media_composition_bindings b ON b.workspace_id=v.workspace_id AND b.work_version_id=v.id
 WHERE t.workspace_id=$1 AND t.id=$2 AND o.job_id=$3 AND v.graph_id=$4`, f.wid, task, finalJob.JobID, approved.GraphID, release.Production.UnitID).Scan(&status, &fullID, &fullManifest, &metered); err != nil || status != "succeeded" || posts != 4 || metered != 40 {
		t.Fatal("continuation did not finish the original task for the original unit", status, posts, metered, err)
	}
	var full media.CompositionManifest
	if err := json.Unmarshal(fullManifest, &full); err != nil || full.Output.DurationMS != 40000 || len(full.Shots) != 4 || full.Shots[0] != manifest.Shots[0] || full.Shots[1] != manifest.Shots[1] || full.Shots[completedSuffix].File.VersionID != failedStatus.Shots[completedSuffix].FileVersionID || len(full.Tracks) != 2 {
		t.Fatal("final manifest did not reuse the exact completed clips", full.Output, err)
	}
	view, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, fullID)
	if err != nil || view.MachineReview != "unknown" || view.Acceptance != "unaccepted" {
		t.Fatal("full film inherited sample axes", view, err)
	}
	if status := readStatus(); status.Status != "succeeded" || status.WorkVersionID != fullID || status.Shots[2].FileVersionID != full.Shots[2].File.VersionID {
		t.Fatal("merchant status did not connect the full film to the original release", status)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		work, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, fullID)
		if err != nil || work.Output == nil {
			return errors.Join(kernel.ErrConflict, err)
		}
		return f.service.authorizeWorkFunding(ctx, tx, creationstore.New(tx, creationstore.References{}), work.Version, *work.Output, true)
	}); err != nil {
		t.Fatal("full-film delivery could not verify original and remaining settlements", err)
	}
	inspectFull, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, f.project, fullID)
	if err != nil || inspectFull.Window == nil || inspectFull.Window.EndMS != 20000 {
		t.Fatal("full film did not expose its independent inspection window", inspectFull, err)
	}
	list, err = f.service.ListWorkReviews(ctx, f.session, f.wid, "")
	if err != nil || len(list.Items) != 1 {
		t.Fatal("could not read the full film and sample in the original works entry", list, err)
	}
	listed := list.Items[0]
	if listed.Review == nil || listed.Review.WorkVersionID != fullID || listed.Review.Acceptance != "unaccepted" ||
		listed.Latest != nil || listed.Sample == nil || listed.Sample.WorkVersionID != version ||
		listed.ReviewWindow == nil || *listed.ReviewWindow != *inspectFull.Window {
		t.Fatal("default full film did not retain its own window and link to the separate sample", listed)
	}
}

func assertM1SuffixResultReplay(t *testing.T, f admissionFixture, task, graph, successfulJob, failedJob string) {
	t.Helper()
	ctx := context.Background()
	var earlierEvent, laterEvent string
	if err := f.db.QueryRow(`
		SELECT earlier.id::text, later.id::text
		FROM workflow_outbox earlier
		JOIN workflow_outbox later ON later.workspace_id=earlier.workspace_id AND later.kind='job_result'
		WHERE earlier.workspace_id=$1 AND earlier.kind='job_result' AND earlier.job_id=$2 AND later.job_id=$3`,
		f.wid, successfulJob, failedJob,
	).Scan(&earlierEvent, &laterEvent); err != nil {
		t.Fatal("read suffix result events", err)
	}

	// The worker has already caught up by reading committed results.
	snapshot := func() string {
		t.Helper()
		var facts string
		err := f.db.QueryRow(`
			SELECT jsonb_build_array(g.revision, g.current_cycle, t.outcome_revision, t.status,
				p.output_id, p.result_id, o.file_version_id, o.digest,
				(SELECT count(*) FROM workflow_job_results WHERE workspace_id=$1),
				(SELECT count(*) FROM creation_stage_publications WHERE workspace_id=$1),
				(SELECT count(*) FROM billing_ledger WHERE workspace_id=$1),
				(SELECT count(*) FROM billing_settlement_actions WHERE workspace_id=$1))::text
			FROM workflow_dags g
			JOIN creation_video_tasks t ON t.workspace_id=g.workspace_id AND t.id=$2
			JOIN creation_stage_publications p ON p.workspace_id=g.workspace_id AND p.job_id=$4
			JOIN creation_stage_outputs o ON o.workspace_id=p.workspace_id AND o.id=p.output_id
			WHERE g.workspace_id=$1 AND g.id=$3`, f.wid, task, graph, successfulJob).Scan(&facts)
		if err != nil {
			t.Fatal("read persisted suffix outcome and settlement", err)
		}
		return facts
	}

	before := snapshot()
	for _, event := range []string{laterEvent, earlierEvent, laterEvent, earlierEvent} {
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			outcome, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
			if err == nil && outcome != "applied" {
				return fmt.Errorf("same-cycle result disposition %q", outcome)
			}
			return err
		}); err != nil {
			t.Fatal("consume suffix result", err)
		}
		reconcileTask(t, f, task, TaskOutcomeTrigger{Kind: "job_result", ID: event})
		if after := snapshot(); after != before {
			t.Fatalf("result notification changed published or settled suffix facts: before=%s after=%s", before, after)
		}
	}
	var receipts int
	if err := f.db.QueryRow(`
		SELECT count(*) FROM workflow_dag_inbox
		WHERE workspace_id=$1 AND graph_id=$2 AND event_id IN ($3,$4)`,
		f.wid, graph, earlierEvent, laterEvent,
	).Scan(&receipts); err != nil || receipts != 2 {
		t.Fatalf("expected each result to be consumed once: %d, %v", receipts, err)
	}
}

func completeM1ExpiredSample(t *testing.T, f admissionFixture, release workflow.StoryboardProduction, doc creation.StoryboardDocument, sample media.CompositionManifest, run func(string) workflow.LeasedJob, expireAgain bool) {
	t.Helper()
	ctx := context.Background()
	task := release.VideoTaskID
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var wait string
		var deadline time.Time
		if err := tx.QueryRowContext(ctx, `SELECT w.id::text,w.expires_at FROM creation_task_waits w JOIN creation_video_tasks t
 ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id AND t.outcome_revision=w.task_revision
 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.kind='sample'`, f.wid, task).Scan(&wait, &deadline); err != nil {
			return err
		}
		return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, wait)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("sample offered new authority before release committed", err)
	}
	if changed, err := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute).ProcessNext(ctx); err != nil || !changed {
		t.Fatal("expired sample did not release unused funding", changed, err)
	}
	page, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].VideoTaskID != task {
		t.Fatal("the original project did not list its expired sample", page, err)
	}
	f.service.sampleProductionReady = false
	disabled, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
	if err != nil || len(disabled.Items) != 0 {
		t.Error("disabled sample policy still advertised a recovery action", disabled, err)
	}
	f.service.sampleProductionReady = true
	offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task)
	if err != nil || offer.StoryboardRevision != doc.Revision || offer.Quantity != "20" || offer.Unit != "second" {
		t.Fatal("expired sample did not offer its exact remaining shots", offer, err)
	}
	quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, doc.ProjectRevision, doc.Revision, "m1-expired-sample")
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "m1-expired-sample-confirm")
	if err != nil || recovery.TaskID != task || recovery.UnitID == release.Production.UnitID {
		t.Fatal("confirmed amount did not fund the same task separately", recovery, err)
	}
	status, err := f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, task, doc.Revision)
	if err != nil || status.Status != "queued" || len(status.Shots) != 4 || status.Shots[0].FileVersionID != sample.Shots[0].File.VersionID || status.Shots[2].State != "queued" {
		t.Fatal("the original storyboard lost its sample clips when the recovery queued", status, err)
	}
	if root := run(workflow.TaskWaitRecoveryKind); root.JobID != recovery.RootJobID {
		t.Fatal("the worker claimed another recovery", root.JobID)
	}
	firstSuffix := run(workflow.TaskWaitRecoveryVideo)
	var intermediateUnit, previousClip string
	var intermediateSeconds int
	if expireAgain {
		if err := f.db.QueryRow(`SELECT file_version_id::text FROM creation_stage_outputs WHERE workspace_id=$1 AND job_id=$2`, f.wid, firstSuffix.JobID).Scan(&previousClip); err != nil {
			t.Fatal(err)
		}
		failed := run(workflow.TaskWaitRecoveryVideo)
		var jobState, nativeState string
		if err := f.db.QueryRow(`SELECT j.status,o.state FROM workflow_jobs j JOIN ai_attempts a ON a.workspace_id=j.workspace_id AND a.job_id=j.id
 JOIN ai_submission_observations o ON o.workspace_id=a.workspace_id AND o.attempt_id=a.id
 WHERE j.workspace_id=$1 AND j.id=$2 ORDER BY o.sequence DESC LIMIT 1`, f.wid, failed.JobID).Scan(&jobState, &nativeState); err != nil || jobState != "failed" || nativeState != "failed" {
			t.Fatal("confirmed provider failure did not terminate its original job", jobState, nativeState, err)
		}
		event, revision := expireM1CurrentRecoveryWait(t, f, task)
		f.service.sampleProductionReady = false
		disabled, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
		if err != nil || len(disabled.Items) != 0 {
			t.Error("disabled sample policy still advertised a repeated recovery", disabled, err)
		}
		f.service.sampleProductionReady = true
		intermediateUnit, intermediateSeconds = recovery.UnitID, 10
		_, recovery = confirmM1WaitRemainderWithKey(t, f, task, event, revision, "second-sample-remainder", "10")
		if recovery.UnitID == intermediateUnit || recovery.UnitID == release.Production.UnitID || recovery.TaskID != task {
			t.Fatal("second remainder did not add independent funding to the original task", recovery)
		}
		run(workflow.TaskWaitRecoveryKind)
	}
	run(workflow.TaskWaitRecoveryVideo)
	finalJob := run(workflow.TaskWaitRecoveryCompose)
	var state, version string
	var manifest []byte
	var original, intermediate, recovered int
	if err := f.db.QueryRow(`SELECT t.status,v.id::text,b.manifest,
 (SELECT COALESCE(sum((s.document->>'MeteredQuantity')::int),0) FROM billing_settlement_actions s WHERE s.workspace_id=t.workspace_id AND s.unit_id=$5 AND s.line_key='video' AND s.kind='complete'),
 (SELECT COALESCE(sum((s.document->>'MeteredQuantity')::int),0) FROM billing_settlement_actions s WHERE s.workspace_id=t.workspace_id AND s.unit_id=NULLIF($6,'')::uuid AND s.line_key='video' AND s.kind='complete'),
 (SELECT COALESCE(sum((s.document->>'MeteredQuantity')::int),0) FROM billing_settlement_actions s WHERE s.workspace_id=t.workspace_id AND s.unit_id=$7 AND s.line_key='video' AND s.kind='complete')
 FROM creation_video_tasks t JOIN creation_task_final_outputs x ON x.workspace_id=t.workspace_id AND x.scope_id=t.execution_scope_id
 JOIN work_versions v ON v.workspace_id=x.workspace_id AND v.id=x.work_version_id
 JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
 JOIN media_composition_bindings b ON b.workspace_id=v.workspace_id AND b.work_version_id=v.id
 WHERE t.workspace_id=$1 AND t.id=$2 AND x.scope_id=$3 AND o.job_id=$4`, f.wid, task, recovery.RootJobID, finalJob.JobID,
		release.Production.UnitID, intermediateUnit, recovery.UnitID).Scan(&state, &version, &manifest, &original, &intermediate, &recovered); err != nil || state != "succeeded" || original != 20 || intermediate != intermediateSeconds || recovered != 20-intermediateSeconds {
		t.Fatal("resumed film did not keep original and remainder settlements", state, original, intermediate, recovered, err)
	}
	var full media.CompositionManifest
	if err := json.Unmarshal(manifest, &full); err != nil || full.Output.DurationMS != 40000 || len(full.Shots) != 4 ||
		full.Shots[0] != sample.Shots[0] || full.Shots[1] != sample.Shots[1] || len(full.Tracks) != 2 {
		t.Fatal("resumed film did not bind the original sample clips", full.Output, err)
	}
	if expireAgain && full.Shots[2].File.VersionID != previousClip && full.Shots[3].File.VersionID != previousClip {
		t.Fatal("resumed film lost its previously completed suffix clip", previousClip)
	}
	status, err = f.service.ReadStoryboardProductionStatus(ctx, f.session, f.wid, f.project, task, doc.Revision)
	if err != nil || status.Status != "succeeded" || status.WorkVersionID != version || len(status.Shots) != 4 ||
		status.Shots[0].FileVersionID != sample.Shots[0].File.VersionID || status.Shots[2].FileVersionID != full.Shots[2].File.VersionID {
		t.Fatal("the original storyboard did not connect its recovered film", status, err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, version)
		if err != nil || view.Output == nil {
			return errors.Join(kernel.ErrConflict, err)
		}
		return f.service.authorizeWorkFunding(ctx, tx, creationstore.New(tx, creationstore.References{}), view.Version, *view.Output, true)
	}); err != nil {
		t.Fatal("resumed film is not deliverable against both units", err)
	}
	inspection, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, f.project, version)
	if err != nil || inspection.Window == nil || inspection.Window.EndMS != 20000 {
		t.Fatal("resumed film did not retain independent inspection", inspection, err)
	}
}
