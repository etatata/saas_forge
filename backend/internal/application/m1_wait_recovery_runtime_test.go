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
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestM1FundedWaitRecoveryRunsOnlyUnfinishedVideo(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	t.Run("first_recovery", func(t *testing.T) { assertM1WaitRecoveryVideo(t, image, 2, false) })
	t.Run("second_recovery", func(t *testing.T) { assertM1WaitRecoveryVideo(t, image, 3, false) })
	t.Run("no_new_output", func(t *testing.T) { assertM1WaitRecoveryVideo(t, image, 3, true) })
}

func assertM1WaitRecoveryVideo(t *testing.T, image string, shots int, noNewOutput bool) {
	t.Helper()
	seconds := 6 / shots
	f, admission, cfg := m1GenerationFixtureWithPlan(t, nil, func(p *catalog.MarketingPlan) {
		p.MaxKeyframes, p.MaxShots = shots, shots
	})
	cfg.Budget.MaxCalls = cfg.Budget.InitialCalls + 1 + 2*int64(shots)
	cfg.Validator = filevault.DockerValidator{Image: image}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image, Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	raw, err := syntheticBlueVideoDuration(t, image, fmt.Sprint(seconds))
	if err != nil {
		t.Fatal(err)
	}
	preview, _ := m1WaitRecoveryPreviewTransport(t, shots)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.Contains(r.URL.Path, "video-synthesis"):
			posts++
			body = fmt.Sprintf(`{"request_id":"wait-resume-submit-%d","output":{"task_id":"wait-resume-video-%d","task_status":"PENDING"}}`, posts, posts)
		case strings.Contains(r.URL.Path, "/tasks/"):
			body = fmt.Sprintf(`{"output":{"task_id":"wait-resume-video-%d","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/wait-resume.mp4"},"usage":{"duration":%d,"input_video_duration":0,"output_video_duration":%d,"video_count":1,"SR":720}}`, posts, seconds, seconds)
		case strings.HasSuffix(r.URL.Path, "wait-resume.mp4"):
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			return preview.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ctx := context.Background()
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	for range shots {
		runM1Stage(t, backend, runtime.Handlers, "keyframe")
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	prepareM1ConfirmedVideo(t, f, admission, cfg, backend, runtime, func(content *creation.StoryboardContent) {
		for i := range content.Shots {
			content.Shots[i].KeyframeVersionID = content.Shots[0].KeyframeVersionID
		}
	})
	first := runM1Stage(t, backend, runtime.Handlers, "video")
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	event, revision := expireM1PartialRun(t, f, backend, admission.VideoTaskID, first)
	quote, receipt := confirmM1WaitRemainder(t, f, admission.VideoTaskID, event, revision)
	runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKind)
	if posts != 1 {
		t.Fatal("recovery root posted native work", posts)
	}
	if noNewOutput {
		failedRun := workflow.LeasedJob{RunID: receipt.RunID, Kind: workflow.TaskWaitRecoveryVideo}
		event, revision = expireM1PartialRun(t, f, backend, admission.VideoTaskID, failedRun)
		quote, receipt = confirmM1WaitRemainderWithKey(t, f, admission.VideoTaskID, event, revision, "resume-no-new-output", fmt.Sprint(2*seconds))
		runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKind)
		if posts != 1 {
			t.Fatal("failed recovery without new output submitted native work", posts)
		}
	}
	resumed := runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryVideo)
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	completed := []workflow.LeasedJob{first, resumed}
	if shots > 2 {
		prior := receipt
		event, revision = expireM1PartialRun(t, f, backend, admission.VideoTaskID, resumed)
		quote, receipt = confirmM1WaitRemainderWithKey(t, f, admission.VideoTaskID, event, revision, "resume-second", fmt.Sprint(seconds))
		if receipt.TaskID != prior.TaskID || receipt.UnitID == prior.UnitID || receipt.RunID == prior.RunID {
			t.Fatal("second recovery did not start a new funded scope on the same task", receipt)
		}
		var previousQuantity, releaseUnit string
		var meteredUnits int
		var released int64
		if err := f.db.QueryRow(`SELECT u.scope#>>'{remainder,0,PreviousQuantity}',p.unit_id::text,
 jsonb_array_length(u.scope#>'{remainder,0,PreviousLogicalUnitIDs}'),a.released
 FROM billing_units u JOIN billing_task_wait_releases p ON p.workspace_id=u.workspace_id AND p.action_id::text=u.scope#>>'{remainder,0,CloseActionID}'
 JOIN billing_settlement_actions a ON a.workspace_id=p.workspace_id AND a.id=p.action_id
 WHERE u.workspace_id=$1 AND u.id=$2 AND p.expiry_event_id=$3`, f.wid, receipt.UnitID, event).Scan(&previousQuantity, &releaseUnit, &meteredUnits, &released); err != nil ||
			previousQuantity != "4" || meteredUnits != 2 || releaseUnit != prior.UnitID || released != quote.MaxCredits {
			t.Fatal("second quote did not carry the previous usage and exact released capacity", previousQuantity, releaseUnit, meteredUnits, released, err)
		}
		runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKind)
		resumed = runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryVideo)
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		completed = append(completed, resumed)
	}
	var settled int64
	if err := f.db.QueryRow(`SELECT COALESCE(sum(a.charged),0) FROM billing_settlement_actions a WHERE a.workspace_id=$1 AND a.unit_id=$2 AND a.kind='complete'`, f.wid, receipt.UnitID).Scan(&settled); err != nil || settled != quote.MaxCredits || posts != shots || resumed.RunID != receipt.RunID {
		t.Fatal("resume did not post once and settle the separately funded remainder", settled, posts, err)
	}
	runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryCompose)
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status, workVersion string
	var rawManifest []byte
	if err := f.db.QueryRow(`SELECT t.status,v.id::text,a.manifest
 FROM creation_video_tasks t JOIN work_versions v ON v.workspace_id=t.workspace_id AND v.video_task_id=t.id
 JOIN media_composition_bindings a ON a.workspace_id=v.workspace_id AND a.work_version_id=v.id
 WHERE t.workspace_id=$1 AND t.id=$2 AND v.run_id=$3`, f.wid, admission.VideoTaskID, receipt.RunID).Scan(&status, &workVersion, &rawManifest); err != nil {
		t.Fatal(err)
	}
	var manifest media.CompositionManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil || len(manifest.Shots) != shots {
		t.Fatal("recorded composition does not contain every clip", len(manifest.Shots), err)
	}
	versions := make(map[string]bool, shots)
	for _, job := range completed {
		var version string
		if err := f.db.QueryRow(`SELECT file_version_id::text FROM creation_stage_outputs WHERE workspace_id=$1 AND job_id=$2`, f.wid, job.JobID).Scan(&version); err != nil {
			t.Fatal(err)
		}
		versions[version] = true
	}
	if len(versions) != shots {
		t.Fatal("published clips did not have distinct version identities", versions)
	}
	for _, shot := range manifest.Shots {
		delete(versions, shot.File.VersionID)
	}
	if status != "succeeded" || posts != shots || len(versions) != 0 {
		t.Fatal("final composition failed to reuse every already generated clip", status, posts, versions)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, workVersion)
		if err != nil {
			return err
		}
		if view.Output == nil {
			return kernel.ErrNotFound
		}
		return f.service.authorizeWorkFunding(ctx, tx, creationstore.New(tx, creationstore.References{}), view.Version, *view.Output, true)
	}); err != nil {
		t.Fatal("delivery could not prove both the original and remainder funding", err)
	}
}

func TestM1FundedWaitRecoveryReusesPublishedPreviewFrame(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	t.Run("new preview", func(t *testing.T) { assertM1WaitRecoveryPreview(t, image, false) })
	t.Run("saved draft", func(t *testing.T) { assertM1WaitRecoveryPreview(t, image, true) })
}

func assertM1WaitRecoveryPreview(t *testing.T, image string, saveDraft bool) {
	t.Helper()
	f, admission, cfg := m1GenerationFixtureWithPlan(t, nil, func(p *catalog.MarketingPlan) {
		p.MaxKeyframes, p.MaxShots = 2, 2
	})
	cfg.Validator = filevault.DockerValidator{Image: image}
	cfg.TrackTaskWaits = true
	preview, frames := m1WaitRecoveryPreviewTransport(t)
	cfg.Client = &http.Client{Transport: preview}
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	first := runM1Stage(t, backend, runtime.Handlers, "keyframe")
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	readPreview := func() MarketingStagePreview {
		t.Helper()
		view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admission.VideoTaskID)
		if err != nil || view.Script == nil {
			t.Fatalf("preview read lost the published original script: %+v, %v", view, err)
		}
		return view
	}
	original := readPreview()
	if original.Status != "running" || len(original.Keyframes) != 1 {
		t.Fatalf("partial original preview lost its first frame: %+v", original)
	}
	event, revision := expireM1PartialRun(t, f, backend, admission.VideoTaskID, first)
	confirmer := f
	confirmerID := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at)
 SELECT $1,'preview-recovery-admin@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, confirmerID, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'admin')`, f.wid, confirmerID); err != nil {
		t.Fatal(err)
	}
	confirmer.session, _, err = f.auth.Login(ctx, identity.Merchant, "preview-recovery-admin@example.test", "input-admission-fixture-only", "", "preview-recovery")
	if err != nil {
		t.Fatal(err)
	}
	quote, receipt := confirmM1WaitRemainder(t, confirmer, admission.VideoTaskID, event, revision)
	if view := readPreview(); view.Status != "queued" || *view.Script != *original.Script || len(view.Keyframes) != 1 || view.Keyframes[0] != original.Keyframes[0] {
		t.Fatalf("queued recovery did not keep its frozen inherited output: %+v", view)
	}
	runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKind)
	if *frames != 1 {
		t.Fatal("recovery root regenerated a preview frame", *frames)
	}
	if view := readPreview(); view.Status != "running" || *view.Script != *original.Script || len(view.Keyframes) != 1 || view.Keyframes[0] != original.Keyframes[0] {
		t.Fatalf("recovered preview lost its exact inherited output: %+v", view)
	}
	fresh := runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKeyframe)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		outcome, err := f.service.reconcileTaskOutcomeTx(ctx, tx, f.wid, admission.VideoTaskID, TaskOutcomeTrigger{}, false)
		if err == nil && outcome.Status != "running" {
			return fmt.Errorf("outcomes announced the preview before adoption: %s", outcome.Status)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE workspace_memberships SET role='member' WHERE workspace_id=$1 AND user_id=$2`, f.wid, confirmerID); err != nil {
		t.Fatal(err)
	}
	if replay, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, confirmer.session, f.wid, f.project, admission.VideoTaskID, quote.ID, "resume-runtime-confirm"); err != nil || replay != receipt {
		t.Fatal("author could not recover the committed receipt after role change", replay, err)
	}
	if err := runtime.Reconcile(ctx); !errors.Is(err, errM1GenerationSuspended) {
		t.Fatal("a revoked confirmer's preview was not suspended", err)
	}
	if _, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("recovered document was adopted without a current confirmer", err)
	}
	if view := readPreview(); view.Status != "running" {
		t.Fatalf("unadopted recovery was reported ready to the merchant: %+v", view)
	}
	if _, err := f.db.Exec(`UPDATE workspace_memberships SET role='admin' WHERE workspace_id=$1 AND user_id=$2`, f.wid, confirmerID); err != nil {
		t.Fatal(err)
	}
	var saved creation.StoryboardDocument
	if saveDraft {
		content := m1WaitRecoveryScript()
		content.Script = "商家手工分镜"
		saved, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{
			ExpectedRevision: "0", ExpectedProjectRevision: fmt.Sprint(revision), Content: content,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal("preview state did not survive reconciliation replay", err)
	}
	var status, oldVersion, newVersion string
	var settled int64
	if err := f.db.QueryRow(`SELECT t.status,a.file_version_id::text,b.file_version_id::text,
  (SELECT COALESCE(sum(x.charged),0) FROM billing_settlement_actions x WHERE x.workspace_id=t.workspace_id AND x.unit_id=$4 AND x.kind='complete')
 FROM creation_video_tasks t JOIN creation_stage_outputs a ON a.workspace_id=t.workspace_id AND a.job_id=$2
 JOIN creation_stage_outputs b ON b.workspace_id=t.workspace_id AND b.job_id=$3 WHERE t.id=$1`, admission.VideoTaskID, first.JobID, fresh.JobID, receipt.UnitID).Scan(&status, &oldVersion, &newVersion, &settled); err != nil {
		t.Fatal(err)
	}
	doc, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if err != nil || status != "awaiting_confirmation" || *frames != 2 || settled != quote.MaxCredits || doc.Confirmed || len(doc.Content.Shots) != 2 {
		t.Fatal("recovered editable preview is not ready with exactly one new frame", status, *frames, settled, doc, err)
	}
	if view := readPreview(); view.Status != "ready" || *view.Script != *original.Script || len(view.Keyframes) != 2 ||
		!((view.Keyframes[0].FileVersionID == oldVersion && view.Keyframes[1].FileVersionID == newVersion) ||
			(view.Keyframes[0].FileVersionID == newVersion && view.Keyframes[1].FileVersionID == oldVersion)) {
		t.Fatalf("merchant preview did not read the exact original and recovered frames: %+v", view)
	}
	var waits int
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND scope_id=$3 AND kind='storyboard'`, f.wid, admission.VideoTaskID, receipt.RootJobID).Scan(&waits); err != nil || waits != 1 {
		t.Fatal("preview did not open exactly one new storyboard wait", waits, err)
	}
	if saveDraft {
		if doc.ID != saved.ID || doc.Revision != saved.Revision || doc.Digest != saved.Digest {
			t.Fatal("recovered preview overwrote the merchant draft", doc, saved)
		}
		return
	}
	firstFrame, secondFrame := doc.Content.Shots[0].KeyframeVersionID, doc.Content.Shots[1].KeyframeVersionID
	if firstFrame == nil || secondFrame == nil || !((*firstFrame == oldVersion && *secondFrame == newVersion) || (*firstFrame == newVersion && *secondFrame == oldVersion)) {
		t.Fatal("recovered preview did not adopt exact old and new files")
	}
}

func m1WaitRecoveryPreviewTransport(t *testing.T, shots ...int) (http.RoundTripper, *int) {
	t.Helper()
	preview := m1PreviewClient(t)
	frames := 0
	content := m1WaitRecoveryScript()
	if len(shots) != 0 {
		content = m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", MaxShots: shots[0], MaxKeyframes: shots[0], AspectRatio: "9:16", Resolution: "720p"}, "CN")
	}
	return m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "text-generation") {
			return m1ScriptResponseForDocument(t, content), nil
		}
		response, err := preview.Transport.RoundTrip(r)
		if err != nil || !strings.Contains(r.URL.Path, "multimodal-generation") {
			return response, err
		}
		message, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			return nil, err
		}
		frames++
		response.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(string(message), "synthetic-preview-image", fmt.Sprintf("wait-resume-frame-%d", frames))))
		return response, nil
	}), &frames
}

func m1WaitRecoveryScript() creation.StoryboardContent {
	plan := catalog.MarketingPlan{DurationMs: "6000", MaxShots: 2, MaxKeyframes: 2, AspectRatio: "9:16", Resolution: "720p"}
	return m1ScriptTemplate(plan, "CN")
}

func expireM1PartialRun(t *testing.T, f admissionFixture, backend WorkflowExecutionBackend, task string, first workflow.LeasedJob) (string, int64) {
	t.Helper()
	ctx := context.Background()
	var failed workflow.LeasedJob
	for {
		job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: first.Kind}}, time.Minute)
		if err != nil || found && (job.JobID == first.JobID || job.RunID != first.RunID) {
			t.Fatal("fixture did not claim an unfinished stage", found, err)
		}
		if !found {
			break
		}
		if err := backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "failed", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}); err != nil {
			t.Fatal(err)
		}
		failed = job
	}
	if failed.JobID == "" {
		t.Fatal("fixture did not reach an unfinished stage")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		origin, err := store.ControlJobScope(ctx, f.wid, failed.JobID)
		if err != nil {
			return err
		}
		_, err = workflow.ReconcileDAGTx(ctx, store, f.wid, origin.GraphID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	waiting, _ := openRecoveryWaitAt(t, f, task, 0)
	return sweepM1ExpiredRecoveryWait(t, f, task, waiting.Revision)
}

func expireM1CurrentRecoveryWait(t *testing.T, f admissionFixture, task string) (string, int64) {
	t.Helper()
	ctx := context.Background()
	var revision int64
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var wait string
		var deadline time.Time
		if err := tx.QueryRowContext(ctx, `SELECT w.id::text,w.expires_at,w.task_revision FROM creation_task_waits w JOIN creation_video_tasks t
 ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id AND t.outcome_revision=w.task_revision AND t.execution_scope_id=w.scope_id
 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.kind='recovery'`, f.wid, task).Scan(&wait, &deadline, &revision); err != nil {
			return err
		}
		return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, wait)
	}); err != nil {
		t.Fatal("worker did not open a recovery wait for its failed job", err)
	}
	return sweepM1ExpiredRecoveryWait(t, f, task, revision)
}

func sweepM1ExpiredRecoveryWait(t *testing.T, f admissionFixture, task string, waitingRevision int64) (string, int64) {
	t.Helper()
	ctx := context.Background()
	worker := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
	if changed, err := worker.ProcessNext(ctx); err != nil || !changed {
		t.Fatal("fixture expiry was not processed", changed, err)
	}
	var event string
	var revision int64
	if err := f.db.QueryRow(`SELECT e.id::text,p.revision FROM creation_task_outcome_events e JOIN projects p ON p.workspace_id=e.workspace_id AND p.id=$4
	 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.revision=$3 AND e.status='user_not_continued'`, f.wid, task, waitingRevision+1, f.project).Scan(&event, &revision); err != nil {
		t.Fatal(err)
	}
	return event, revision
}

func confirmM1WaitRemainder(t *testing.T, f admissionFixture, task, event string, revision int64) (billing.Quote, workflow.TaskWaitRecoveryReceipt) {
	t.Helper()
	return confirmM1WaitRemainderWithKey(t, f, task, event, revision, "resume-runtime", "")
}

func confirmM1WaitRemainderWithKey(t *testing.T, f admissionFixture, task, event string, revision int64, key, quantity string) (billing.Quote, workflow.TaskWaitRecoveryReceipt) {
	t.Helper()
	ctx := context.Background()
	page, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].VideoTaskID != task || page.Items[0].ExpiredAt.IsZero() || page.NextCursor != nil {
		t.Fatal("could not find the original expired task from the project", page, err)
	}
	after, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, task)
	if err != nil || len(after.Items) != 0 || after.NextCursor != nil {
		t.Fatal("project wait cursor did not exclude the preceding task", after, err)
	}
	offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task)
	if err != nil || offer.VideoTaskID != task || offer.ExpiryEventID != event || offer.ProjectRevision != fmt.Sprint(revision) || offer.Quantity == "" || (quantity != "" && offer.Quantity != quantity) {
		t.Fatal("could not discover the exact current released remainder", offer, err)
	}
	quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, offer.ProjectRevision, offer.StoryboardRevision, key+"-quote")
	if err != nil {
		t.Fatal(err)
	}
	future := *f.service
	future.now = func() time.Time { return quote.ExpiresAt.Add(time.Minute) }
	expired, err := future.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, offer.ProjectRevision, offer.StoryboardRevision, key+"-quote")
	if err != nil || expired.ID != quote.ID || expired.Status != "expired" || !expired.ExpiresAt.Equal(quote.ExpiresAt) {
		t.Fatal("quote replay did not preserve identity and show elapsed expiry", expired, err)
	}
	receipt, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, key+"-confirm")
	if err != nil {
		t.Fatal(err)
	}
	active, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
	if err != nil || len(active.Items) != 0 {
		t.Fatal("a resumed task still appeared as currently expired", active, err)
	}
	return quote, receipt
}
