package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"

	"strconv"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestContinueSampleProductionRequiresCurrentExactApprovedFile(t *testing.T) {
	t.Run("continues_before_deadline", func(t *testing.T) { testSampleContinuationLifecycle(t, "continue") })
	t.Run("expires_with_unused_funding", func(t *testing.T) { testSampleContinuationLifecycle(t, "expire") })
	t.Run("rejects_mismatched_render", func(t *testing.T) { testSampleContinuationLifecycle(t, "mismatched render") })
}

func testSampleContinuationLifecycle(t *testing.T, scenario string) {
	t.Helper()
	imageID := os.Getenv("TEST_MEDIA_IMAGE")
	if imageID == "" {
		t.Skip("isolated media decoder required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	spec := json.RawMessage(`{"durationMs":"30000","aspectRatio":"9:16","resolution":"720p","schemaVersion":1}`)
	f, request, cfg := m1GenerationFixtureWithMetering(t, func(f admissionFixture, input *creation.InputContent) {
		var version string
		if err := f.db.QueryRow(`SELECT published_version_id::text FROM platform_skills WHERE id=$1`, f.skillID).Scan(&version); err != nil {
			t.Fatal(err)
		}
		input.SkillVersionID = &version
	}, func(plan *catalog.MarketingPlan) {
		plan.SamplePolicy, plan.DurationMs, plan.MaxShots, plan.MaxKeyframes = catalog.SampleFirstV1, "30000", 3, 3
	}, m1MeteringFixture{VideoUnit: "second", ScriptTierSpec: spec, SampleScopeFixture: true})
	cfg.Validator = filevault.DockerValidator{Image: imageID}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	var frame bytes.Buffer
	if err := png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	upload, license := uploadSampleContinuationFile(t, ctx, f, f.service.assets, "sample-frame.png", "image/png", frame.Bytes())
	tone, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", "--tmpfs", "/tmp:rw,size=1048576", imageID,
		"sh", "-ec", "ffmpeg -v error -f lavfi -i sine=frequency=440:sample_rate=16000 -t 6 -c:a pcm_s16le /tmp/source.wav && cat /tmp/source.wav").Output()
	if err != nil {
		t.Fatal(err)
	}
	narration, _ := uploadSampleContinuationFile(t, ctx, f, f.service.assets, "sample-narration.wav", "audio/wav", tone)
	content := storyboardContent()
	content.DurationMs = "30000"
	content.AudioTracks = []creation.StoryboardAudio{{ID: "narration", FileVersionID: narration.VersionID, StartMs: "18000", EndMs: "24000", OffsetMs: "0"}}
	content.Shots = nil
	for i := range 3 {
		content.Shots = append(content.Shots, creation.StoryboardShot{ID: "shot-" + strconv.Itoa(i), Title: "合成商品",
			StartMs: strconv.Itoa(i * 10000), EndMs: strconv.Itoa((i + 1) * 10000), CharacterIDs: []string{}, KeyframeVersionID: &upload.VersionID})
	}
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if err != nil {
		t.Fatal(err)
	}
	f.service.sampleProductionReady = true
	completeSyntheticPreview(t, f, request.VideoTaskID, cfg.Objects)
	release, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: request.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "sample-source"})
	if err != nil {
		t.Fatal(err)
	}
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, request.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := m1SampleProductionPlans(doc, budget.Lines, release.Production)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	claim := func(kind string) workflow.LeasedJob {
		t.Helper()
		job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: kind}}, 60*time.Second)
		if err != nil || !found {
			t.Fatal(kind, found, err)
		}
		return job
	}
	root := claim("storyboard_production")
	var graph workflow.DAG
	if err := backend.Complete(ctx, root, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		var err error
		graph, err = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plans.First)
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", imageID, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=30", "-t", "10", "-an", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	var sourceAudio filevault.ReadyFileVersion
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		sourceAudio, err = m1ReadyVersion(ctx, tx, f.wid, narration.VersionID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	manifest := media.CompositionManifest{Schema: 1, WorkspaceID: f.wid,
		Output: media.CompositionSpec{Width: 720, Height: 1280, FPS: 30, DurationMS: release.Production.FirstEndMS, Audio: true},
		Tracks: []media.CompositionTrack{{File: sourceAudio, AtMS: 18000, DurationMS: 2000, GainMilli: 1000}},
	}
	clips := map[string]filevault.ReadyFileVersion{}
	for range release.Production.FirstShotCount {
		job := claim("video")
		cmd, err := backend.Load(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		clips[cmd.Command.Node.Key] = publishSampleContinuationClip(t, ctx, f, cfg, backend, job, cmd.Command.Node.Key, raw, budget, doc)
	}
	for _, key := range plans.Reuse {
		manifest.Shots = append(manifest.Shots, media.CompositionShot{File: clips[key], DurationMS: 10000, Fit: "contain"})
	}
	if scenario == "mismatched render" {
		manifest.Shots[0], manifest.Shots[1] = manifest.Shots[1], manifest.Shots[0]
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := compileM1Composition(manifest)
	if err != nil {
		t.Fatal(err)
	}
	version, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, WorkVersionInput{GraphID: graph.ID, NodeKey: workflow.SampleComposeNode})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := media.BindCompositionPlanTx(ctx, mediastore.New(tx), f.wid, version.ID, plan)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stage, err := NewCompositionStage(f.transactions, f.creation, cfg.Objects, CompositionStageConfig{
		Render: media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "sample"), Image: imageID, Timeout: 30 * time.Second, MaxInputBytes: 16 << 20, MaxOutputBytes: 16 << 20, TemporaryBytes: 24 << 20},
		Clock:  f.now, Plan: func(context.Context, WorkflowStageInput) (media.CompositionPlan, error) { return plan, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	compose := claim("compose")
	work, err := backend.Load(ctx, compose)
	if err != nil {
		t.Fatal(err)
	}
	reconcileTask(t, f, request.VideoTaskID, TaskOutcomeTrigger{})
	var waiting bool
	if err := f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND kind='sample')`, f.wid, request.VideoTaskID).Scan(&waiting); err != nil || waiting {
		t.Fatal("sample wait opened before the composition result", waiting, err)
	}
	outcome, err := stage.Execute(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Complete(ctx, compose, kernel.NewID(), outcome); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if scenario == "mismatched render" {
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := f.service.ReconcileTaskOutcomeTx(ctx, tx, f.wid, request.VideoTaskID, TaskOutcomeTrigger{})
			return err
		})
		if !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("sample with a different clip sequence opened a wait", err)
		}
		return
	}
	projected := reconcileTask(t, f, request.VideoTaskID, TaskOutcomeTrigger{})
	var waitID string
	var deadline, remindAt time.Time
	if err := f.db.QueryRow(`SELECT id::text,expires_at,remind_at FROM creation_task_waits
 WHERE workspace_id=$1 AND video_task_id=$2 AND scope_id=$3 AND task_revision=$4 AND kind='sample'`, f.wid, request.VideoTaskID, root.JobID, projected.Revision).Scan(&waitID, &deadline, &remindAt); err != nil {
		t.Fatal("published and settled sample did not open a frozen wait", err)
	}
	if replay := reconcileTask(t, f, request.VideoTaskID, TaskOutcomeTrigger{}); projected != replay || projected.Status != "running" || projected.Cycle != 1 {
		t.Fatal("sample replay refreshed the wait or terminated the original task", projected, replay)
	}
	expire := func() {
		t.Helper()
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, waitID)
		}); err != nil {
			t.Fatal(err)
		}
	}
	out := readWorkOutput(t, f, version.ID)
	input := SampleContinuationInput{TaskID: request.VideoTaskID, File: WorkReviewFile{FileID: out.File.FileID, FileVersionID: out.File.VersionID, SHA256: out.File.SHA256},
		StoryboardRevision: doc.Revision, ProjectRevision: doc.ProjectRevision, StoryboardDigest: doc.Digest, ActionID: kernel.NewID()}
	confirm := func(in SampleContinuationInput) (SampleContinuationReceipt, error) {
		return f.service.ContinueSampleProduction(ctx, f.session, f.wid, f.project, version.ID, in)
	}
	assertNoContinuation := func() {
		t.Helper()
		var receipts, remaining, finals int
		if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_sample_continuations),
 (SELECT count(*) FROM workflow_dag_nodes WHERE node_key='video_2'),
 (SELECT count(*) FROM creation_task_final_outputs)`).Scan(&receipts, &remaining, &finals); err != nil || receipts != 0 || remaining != 0 || finals != 0 {
			t.Fatal("unexpected effect before continuation", receipts, remaining, finals, err)
		}
	}
	assertNoContinuation()
	if _, err := confirm(input); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("unknown machine review released continuation", err)
	}
	assess := NewWorkAssessments(f.transactions, f.service, axesConfig())
	if _, err := assess.RecordMachineReview(ctx, f.wid, axesInput(version, out, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	ref := WorkFileResource{ProjectID: f.project, TaskID: input.TaskID, WorkVersionID: version.ID, FileID: input.File.FileID, FileVersionID: input.File.FileVersionID, SHA256: input.File.SHA256}
	playback, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, WorkReviewPlayback)
	playbackSum := sha256.Sum256(playback)
	if err != nil || hex.EncodeToString(playbackSum[:]) != input.File.SHA256 {
		t.Fatal("actual sample could not be reviewed", err)
	}
	if scenario == "expire" {
		var installedBeforeDeadline bool
		crossed := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			revision, _ := strconv.ParseInt(doc.ProjectRevision, 10, 64)
			source, plan, err := f.service.sampleContinuationSource(ctx, tx, f.wid, ref, doc, revision)
			if err != nil {
				return err
			}
			// Compress the frozen wait only inside this test transaction. The
			// original waiting record is restored when the transaction rolls back.
			if _, err := tx.ExecContext(ctx, `ALTER TABLE creation_task_waits DISABLE TRIGGER task_wait_immutable`); err != nil {
				return err
			}
			var short time.Time
			if err := tx.QueryRowContext(ctx, `UPDATE creation_task_waits SET expires_at=cutoff.at,
 opened_at=cutoff.at-timeout_hours*interval '1 hour',remind_at=cutoff.at-reminder_hours*interval '1 hour'
 FROM (SELECT clock_timestamp()+interval '2 seconds' AS at) cutoff WHERE id=$1 RETURNING expires_at`, waitID).Scan(&short); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `ALTER TABLE creation_task_waits ENABLE TRIGGER task_wait_immutable`); err != nil {
				return err
			}
			if _, err := workflow.InstallSampleContinuationTx(ctx, workflowstore.New(tx), f.session.UserID, input.ActionID, source, plan, func() error { return nil }); err != nil {
				return err
			}
			installedBeforeDeadline = true
			_, err = tx.ExecContext(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM ($1::timestamptz-clock_timestamp())))+0.05)`, short)
			return err
		})
		if !installedBeforeDeadline || crossed == nil || !strings.Contains(crossed.Error(), "WORKFLOW_SAMPLE_CONTINUATION_WAIT_CLOSED") {
			t.Fatal("continuation was not rolled back after crossing the deadline", installedBeforeDeadline, crossed)
		}
		assertNoContinuation()
		for range 2 {
			if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				return remindTaskWaitTx(ctx, tx, waitTestClock{creationstore.New(tx, creationstore.References{}), remindAt}, f.wid, waitID)
			}); err != nil {
				t.Fatal(err)
			}
		}
		var reminders int
		if err := f.db.QueryRow(`SELECT count(*) FROM ops_notification_receipts WHERE wait_reminder_id=$1`, waitID).Scan(&reminders); err != nil || reminders != 1 {
			t.Fatal("sample wait did not issue exactly one reminder", reminders, err)
		}
		expire()
		worker := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
		if changed, err := worker.ProcessNext(ctx); err != nil || !changed {
			t.Fatal("sample expiry did not reconcile released funding", changed, err)
		}
		var used, released int64
		var status string
		line, err := m1StageLine(budget.Lines, "video.image_to_video")
		if err != nil {
			t.Fatal(err)
		}
		max, err := strconv.ParseInt(line.MaxCredits, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.QueryRow(`SELECT t.status,sum(a.charged),sum(a.released) FROM creation_video_tasks t
 JOIN billing_settlement_actions a ON a.workspace_id=t.workspace_id AND a.unit_id=$3 AND a.line_key=$4
 WHERE t.workspace_id=$1 AND t.id=$2 GROUP BY t.status`, f.wid, input.TaskID, budget.BaseUnitID, line.Key).Scan(&status, &used, &released); err != nil ||
			status != "user_not_continued" || used <= 0 || released <= 0 || used+released != max {
			t.Fatal("expiry did not preserve the settled sample and release only unused video", status, used, released, max, err)
		}
		if _, err := confirm(input); !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("expired sample allowed its old continuation authorization", err)
		}
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			revision, _ := strconv.ParseInt(doc.ProjectRevision, 10, 64)
			source, plan, err := f.service.sampleContinuationSource(ctx, tx, f.wid, ref, doc, revision)
			if err != nil {
				return err
			}
			_, err = workflow.InstallSampleContinuationTx(ctx, workflowstore.New(tx), f.session.UserID, input.ActionID, source, plan, func() error { return nil })
			return err
		}); err == nil || !strings.Contains(err.Error(), "WORKFLOW_SAMPLE_CONTINUATION_WAIT_CLOSED") {
			t.Fatal("persistence allowed a continuation without the frozen wait", err)
		}
		if retained, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, WorkReviewPlayback); err != nil || sha256.Sum256(retained) != playbackSum {
			t.Fatal("expired wait lost its original published sample", err)
		}
		assertNoContinuation()
		offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, input.TaskID)
		if err != nil || offer.Capability != "video.image_to_video" || offer.Quantity != "10" || offer.Unit != "second" || offer.StoryboardRevision != doc.Revision {
			t.Fatal("expired sample did not offer only its uncompleted remainder", offer, err)
		}
		quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, input.TaskID, offer.ExpiryEventID, doc.ProjectRevision, doc.Revision, "sample-remainder-quote")
		if err != nil || quote.MaxCredits != released {
			t.Fatal("sample remainder quote did not isolate the unused video", quote, err)
		}
		if _, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryKind}}, time.Minute); err != nil || found {
			t.Fatal("a quote without renewed authorization queued remainder work", found, err)
		}
		recovered, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, input.TaskID, quote.ID, "sample-remainder-confirm")
		if err != nil || recovered.TaskID != input.TaskID || recovered.UnitID == budget.BaseUnitID || recovered.ExpiryEventID != offer.ExpiryEventID {
			t.Fatal("sample remainder did not renew authority on the original task", recovered, err)
		}
		if replay, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, input.TaskID, quote.ID, "sample-remainder-confirm"); err != nil || replay != recovered {
			t.Fatal("sample remainder confirmation replay diverged", replay, err)
		}
		return
	}
	wrong := input
	wrong.File.SHA256 = strings.Repeat("f", 64)
	if _, err := confirm(wrong); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("wrong sample file allowed", err)
	}
	wrong = input
	wrong.StoryboardRevision = "9999"
	if _, err := confirm(wrong); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("old storyboard accepted", err)
	}
	reservationStatus := func(status string) {
		t.Helper()
		if _, err := f.db.Exec(`UPDATE billing_reservations SET status=$1 WHERE workspace_id=$2 AND billing_unit_id=$3 AND kind='generation'`, status, f.wid, budget.BaseUnitID); err != nil {
			t.Fatal(err)
		}
	}
	reservationStatus("released")
	if _, err := confirm(input); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("released reservation allowed a new continuation", err)
	}
	assertNoContinuation()
	reservationStatus("open")
	if _, err := f.db.Exec(`CREATE FUNCTION fail_sample_continuation_write() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_CONTINUATION_WRITE_FAILURE'; END $$`); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workflow_sample_continuations", "workflow_dags", "workflow_dag_outbox"} {
		if _, err := f.db.Exec(fmt.Sprintf(`CREATE TRIGGER fail_sample_write BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION fail_sample_continuation_write()`, table)); err != nil {
			t.Fatal(err)
		}
		if _, err := confirm(input); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_CONTINUATION_WRITE_FAILURE") {
			t.Fatal("failed write did not abort continuation", table, err)
		}
		if _, err := f.db.Exec(fmt.Sprintf(`DROP TRIGGER fail_sample_write ON %s`, table)); err != nil {
			t.Fatal(err)
		}
		assertNoContinuation()
	}
	uid := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at)
 SELECT $1,'sample-concurrent@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'admin')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	other, _, err := f.auth.Login(ctx, identity.Merchant, "sample-concurrent@example.test", "input-admission-fixture-only", "", "sample-continuation")
	if err != nil {
		t.Fatal(err)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	type result struct {
		receipt SampleContinuationReceipt
		err     error
	}
	results := make(chan result, 2)
	for _, actor := range []identity.Session{f.session, other} {
		go func() {
			got, err := f.service.ContinueSampleProduction(ctx, actor, f.wid, f.project, version.ID, input)
			results <- result{got, err}
		}()
	}
	first, second := <-results, <-results
	got := first.receipt
	if first.err != nil || second.err != nil || first.receipt != second.receipt || got.GraphID == "" || got.WorkVersionID != version.ID {
		t.Fatal("concurrent continuation drifted", first, second)
	}
	if gotAgain, err := confirm(input); err != nil || gotAgain != got {
		t.Fatal("continuation replay drifted", gotAgain, err)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("continuation changed original financial authority")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		posted, err := creation.RecordTaskWaitReminderTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), remindAt}, f.wid, waitID)
		if posted {
			return errors.New("continued sample emitted a stale reminder")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	expire()
	if after := reconcileTask(t, f, input.TaskID, TaskOutcomeTrigger{}); after.ScopeID != projected.ScopeID || after.Cycle != projected.Cycle+1 || after.Status != "running" {
		t.Fatal("old wait expired or rewrote an authorized continuation", after)
	}
	reservationStatus("settled")
	if gotAgain, err := confirm(input); err != nil || gotAgain != got {
		t.Fatal("settled reservation hid the committed receipt", gotAgain, err)
	}
	reservationStatus("open")
	var remainder workflow.DAG
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		persisted, found, err := store.FindSampleContinuationRelease(ctx, f.wid, release.ID)
		if err != nil {
			return err
		}
		if !found || !reflect.DeepEqual(persisted.Source.Narration, []workflow.ContinuationFile{continuationFile(sourceAudio)}) {
			return errors.New("continuation did not freeze exact narration")
		}
		remainder, err = store.ReadDAG(ctx, f.wid, got.GraphID)
		return err
	}); err != nil || remainder.RootJobID != out.JobID || remainder.Scope.CommandKind != workflow.SampleContinuationCommand ||
		remainder.Scope.RunID != graph.Scope.RunID || remainder.NodeCount != 2 {
		t.Fatal("remainder graph does not retain original authority", remainder, err)
	}
	view, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, version.ID)
	if err != nil || view.Acceptance != "unaccepted" || view.DeliveryRequestable {
		t.Fatal("continuation changed acceptance", view, err)
	}
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal("worker could not claim the authorized remainder", found, err)
	}
	execution, err := backend.Load(ctx, job)
	if err != nil || execution.Command.SampleContinuation == nil || execution.Command.SampleContinuation.ID != got.ID || execution.Command.Node == nil || execution.Command.Node.Key != "video_2" {
		t.Fatal("remainder job was not bound to the approved continuation", err)
	}
	if err := f.service.assets.RevokeLicense(ctx, f.session, f.wid, license.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := confirm(input); err == nil {
		t.Fatal("continuation replay bypassed current license")
	}
}

func uploadSampleContinuationFile(t *testing.T, ctx context.Context, f admissionFixture, library *assets.Service, name, mime string, raw []byte) (assets.Upload, assets.License) {
	t.Helper()
	sum := sha256.Sum256(raw)
	upload, err := library.Create(ctx, f.session, f.wid, assets.Input{Name: name, ContentType: mime, ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := library.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	upload, err = library.Complete(ctx, f.session, f.wid, upload.ID)
	if err != nil {
		t.Fatal(err)
	}
	license, err := library.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: upload.VersionID,
		RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:sample-continuation"})
	if err != nil {
		t.Fatal(err)
	}
	return upload, license
}

func publishSampleContinuationClip(t *testing.T, ctx context.Context, f admissionFixture, cfg M1GenerationConfig, backend WorkflowExecutionBackend, job workflow.LeasedJob, key string, raw []byte, budget billing.MarketingBudget, doc creation.StoryboardDocument) filevault.ReadyFileVersion {
	t.Helper()
	id := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, err := filevault.ValidateGenerated(ctx, cfg.Objects, cfg.Validator, id, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	record, err := file.Record()
	if err != nil {
		t.Fatal(err)
	}
	line, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		t.Fatal(err)
	}
	index, err := strconv.Atoi(strings.TrimPrefix(key, "video_"))
	if err != nil {
		t.Fatal(err)
	}
	var registered filevault.ReadyFileVersion
	proof := kernel.NewID()
	err = backend.Complete(ctx, job, proof, WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		source, err := catalogreadmodel.New(tx).ReadExecutionSource(ctx, line.CapabilityVersionID, line.TierVersionID, cfg.Budget.Provider, cfg.Budget.AccountRef, cfg.Budget.Region)
		if err != nil {
			return err
		}
		snapshot, err := catalog.ResolveExecutionSnapshot(source)
		if err != nil {
			return err
		}
		attempt, err := ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: f.wid, RunID: job.RunID, JobID: job.JobID,
			UnitID: budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(snapshot.Selection), Metadata: ai.AttemptMetadata{InputDigest: record.SHA256}}, f.now())
		if err != nil {
			return err
		}
		registered, err = filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file)
		if err != nil {
			return err
		}
		if err := assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, f.creation)), f.wid, registered.VersionID,
			assets.LicenseSubject{SubjectType: "file", SubjectID: *doc.Content.Shots[index].KeyframeVersionID}, f.now()); err != nil {
			return err
		}
		s := creationstore.New(tx, creationstore.References{})
		out, err := creation.StageOutputTx(ctx, s, creation.StageOutput{ID: kernel.NewID(), WorkspaceID: f.wid, ProjectID: f.project,
			TaskID: job.VideoTaskID, RequestID: job.RequestID, RunID: job.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID,
			Kind: "video", ItemKey: doc.Content.Shots[index].ID, InputDigest: attempt.Metadata.InputDigest, Digest: registered.SHA256,
			FileID: registered.FileID, FileVersionID: registered.VersionID, ContentType: record.Media.ContentType,
			ByteSize: registered.ByteSize, Width: record.Media.Width, Height: record.Media.Height, DurationMS: 10000, CreatedAt: f.now()})
		if err != nil {
			return err
		}
		if err := creation.PublishStageOutputTx(ctx, s, out, result.ID); err != nil {
			return err
		}
		if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), result, out.Digest); err != nil {
			return err
		}
		pay := billingstore.New(tx)
		quote, err := pay.GenerationQuoteID(ctx, f.wid, budget.BaseUnitID)
		if err != nil {
			return err
		}
		_, err = f.service.billing.ApplySettlementTx(ctx, pay, f.wid, quote, line.Key, proof, proof, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return billing.SettlementFact{Kind: "complete", Reason: "initial", OriginalActionID: "", LogicalUnitID: kernel.NewID(), RepairScopeID: budget.ID,
				OutputID: out.ID, OutputDigest: out.Digest, Quantity: "10", PolicyVersion: billing.M1SettlementPolicy, ProofID: proof}, nil
		})
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	return registered
}
