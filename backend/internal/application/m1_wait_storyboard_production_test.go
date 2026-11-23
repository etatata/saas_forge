package application

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
)

func TestM1ExpiredStoryboardStartsProductionOnTheOriginalTask(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	t.Run("original plan", func(t *testing.T) { testM1ExpiredStoryboardProduction(t, image, "", 0) })
	t.Run("short plan with sample policy", func(t *testing.T) { testM1ExpiredStoryboardProduction(t, image, catalog.SampleFirstV1, 0) })
	t.Run("recovered preview", func(t *testing.T) { testM1ExpiredStoryboardProduction(t, image, "", 1) })
	t.Run("twice recovered preview", func(t *testing.T) { testM1ExpiredStoryboardProduction(t, image, catalog.SampleFirstV1, 2) })
}

func testM1ExpiredStoryboardProduction(t *testing.T, image, samplePolicy string, previewRecoveries int) {
	t.Helper()
	shots := 1 + previewRecoveries
	seconds := fmt.Sprint(6 / shots)
	f, admission, cfg := m1GenerationFixtureWithPlan(t, nil, func(p *catalog.MarketingPlan) {
		p.SamplePolicy, p.MaxShots, p.MaxKeyframes = samplePolicy, shots, shots
	})
	cfg.Budget.MaxCalls = cfg.Budget.InitialCalls + 1 + 2*int64(shots)
	cfg.Validator = filevault.DockerValidator{Image: image}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image,
		Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	raw, err := syntheticBlueVideoDuration(t, image, seconds)
	if err != nil {
		t.Fatal(err)
	}
	preview := m1PreviewClient(t).Transport
	if previewRecoveries > 0 {
		preview, _ = m1WaitRecoveryPreviewTransport(t, shots)
	}
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.Contains(r.URL.Path, "video-synthesis"):
			posts++
			body = fmt.Sprintf(`{"request_id":"storyboard-wait-submit-%d","output":{"task_id":"storyboard-wait-video-%d","task_status":"PENDING"}}`, posts, posts)
		case strings.Contains(r.URL.Path, "/tasks/"):
			body = fmt.Sprintf(`{"output":{"task_id":"storyboard-wait-video-%d","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/storyboard-wait.mp4"},"usage":{"duration":%s,"input_video_duration":0,"output_video_duration":%s,"video_count":1,"SR":720}}`, posts, seconds, seconds)
		case strings.HasSuffix(r.URL.Path, "storyboard-wait.mp4"):
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			return preview.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ctx := context.Background()
	worker, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	runM1Stage(t, backend, worker.Handlers, "stage_start")
	if err := worker.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	keyframe := runM1Stage(t, backend, worker.Handlers, "keyframe")
	if err := worker.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	task := admission.VideoTaskID
	var previewRecovery workflow.TaskWaitRecoveryReceipt
	var originalExpiry string
	for round := range previewRecoveries {
		event, revision := expireM1PartialRun(t, f, backend, task, keyframe)
		if round == 0 {
			originalExpiry = event
		}
		_, previewRecovery = confirmM1WaitRemainderWithKey(t, f, task, event, revision, fmt.Sprintf("resume-preview-%d", round), fmt.Sprint(previewRecoveries-round))
		runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryKind)
		keyframe = runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryKeyframe)
		if err := worker.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if previewRecoveries > 0 {
		previewDoc, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
		if err != nil || len(previewDoc.Content.Shots) != shots {
			t.Fatal("recovered storyboard has no complete frame sequence", err)
		}
		for _, shot := range previewDoc.Content.Shots[1:] {
			if shot.KeyframeVersionID == nil {
				t.Fatal("recovered storyboard is missing a frame", shot.ID)
			}
			_, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: *shot.KeyframeVersionID,
				RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-recovered-frame"})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	doc := prepareM1ProductionDocument(t, f)
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, task)
	if err != nil {
		t.Fatal(err)
	}
	var previewCharge int64
	if err := f.db.QueryRow(`SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions WHERE workspace_id=$1 AND unit_id=$2 AND kind='complete'`, f.wid, budget.BaseUnitID).Scan(&previewCharge); err != nil || previewCharge < 1 {
		t.Fatal("the original preview was not settled", previewCharge, err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var wait string
		var deadline time.Time
		if err := tx.QueryRowContext(ctx, `SELECT w.id::text,w.expires_at FROM creation_task_waits w
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id AND t.outcome_revision=w.task_revision
 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.kind='storyboard'`, f.wid, task).Scan(&wait, &deadline); err != nil {
			return err
		}
		return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, wait)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("production quote was visible before the release proof committed", err)
	}
	assertRecoveryAction := func(want bool) {
		t.Helper()
		status, err := f.service.ReadMarketingTaskStatus(ctx, f.session, f.wid, f.project, task)
		if err != nil || slices.Contains(status.AllowedActions, "request_recovery_quote") != want {
			t.Fatalf("status recovery availability = %v, want %v, %v", status.AllowedActions, want, err)
		}
	}
	assertRecoveryAction(false)
	view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, task)
	if err != nil || view.Status != "ready" || view.ProductionConfirmable || view.Script == nil || len(view.Keyframes) != shots {
		t.Fatal("expiry hid the original artifacts or left production confirmation open", view.Status, view.ProductionConfirmable, len(view.Keyframes), err)
	}
	if _, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: task, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "expired-before-release"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("ordinary release recovered an expired task before funds sweep", err)
	}
	if changed, err := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute).ProcessNext(ctx); err != nil || !changed {
		t.Fatal("original expiry did not release its unused capacity", changed, err)
	}
	if previewRecoveries > 0 {
		var finalized bool
		var released int64
		if err := f.db.QueryRow(`SELECT p.completed_at IS NOT NULL,a.released FROM billing_task_wait_release_progress p
 JOIN billing_task_wait_releases r ON r.expiry_event_id=p.expiry_event_id
 JOIN billing_settlement_actions a ON a.workspace_id=r.workspace_id AND a.id=r.action_id
 WHERE r.workspace_id=$1 AND r.unit_id=$2`, f.wid, previewRecovery.UnitID).Scan(&finalized, &released); err != nil || !finalized || released != 0 {
			t.Fatal("second expiry did not finalize just the fully consumed image line", finalized, released, err)
		}
	}
	if _, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: task, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "expired-standard"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("old reservation still started production", err)
	}
	offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task)
	if err != nil || offer.StoryboardRevision != doc.Revision || offer.Capability != "video.image_to_video" || offer.Quantity != "6" || posts != 0 {
		t.Fatal("wrong funded scope for the expired storyboard", offer, posts, err)
	}
	assertRecoveryAction(true)
	page, err := f.service.ListProjectTaskWaitRecoveries(ctx, f.session, f.wid, f.project, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].VideoTaskID != task {
		t.Fatal("expired storyboard was not discoverable from its project", page, err)
	}
	if _, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, offer.ProjectRevision, "", "omit-reviewed-storyboard"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("quote accepted without reviewing a storyboard revision", err)
	}
	quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, offer.ProjectRevision, doc.Revision, "first-storyboard-quote")
	if err != nil || quote.MaxCredits < 1 {
		t.Fatal(quote, err)
	}
	doc.Content.AspectRatio = "1:1"
	doc = updateWaitProductionDocument(t, f, doc)
	if _, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task); !errors.Is(err, ErrMarketingPlanLimit) {
		t.Fatal("expired wait bypassed the original marketing plan's aspect ratio", err)
	}
	assertRecoveryAction(false)
	doc.Content.AspectRatio = "9:16"
	doc.Content.Script += " 最新已确认内容。"
	doc = updateWaitProductionDocument(t, f, doc)
	if _, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "stale-storyboard"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("an older reviewed document acquired a reservation", err)
	}
	quote, err = f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID, offer.ProjectRevision, doc.Revision, "latest-storyboard-quote")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "latest-storyboard")
	if err != nil || receipt.TaskID != task {
		t.Fatal("recovery did not advance the original task", receipt, err)
	}
	assertRecoveryAction(false)
	if previewRecoveries > 0 {
		var proofEvent, proofUnit string
		var confirmations int
		if err := f.db.QueryRow(`SELECT r.expiry_event_id::text,r.unit_id::text,
 (SELECT count(*) FROM billing_units used WHERE used.workspace_id=r.workspace_id AND used.quote_status='confirmed'
  AND used.scope#>>'{remainder,0,CloseActionID}'=r.action_id::text)
 FROM billing_units u JOIN billing_task_wait_releases r ON r.workspace_id=u.workspace_id AND r.action_id::text=u.scope#>>'{remainder,0,CloseActionID}'
	WHERE u.workspace_id=$1 AND u.id=$2 AND u.quote_status='confirmed' AND r.line_key=u.scope#>>'{demand,lineKey}'
   AND u.scope->>'expiryEventId'=$3`, f.wid, receipt.UnitID, offer.ExpiryEventID).Scan(&proofEvent, &proofUnit, &confirmations); err != nil ||
			proofEvent != originalExpiry || proofUnit != budget.BaseUnitID || confirmations != 1 {
			t.Fatal("production did not consume the original video release proof once", proofEvent, proofUnit, confirmations, err)
		}
	}
	root := runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryKind)
	if root.JobID != receipt.RootJobID || posts != 0 {
		t.Fatal("the root made native calls or changed identity", root, posts)
	}
	expectedCurrentAttempts := shots
	for n := 0; n < shots; n++ {
		video := runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryVideo)
		if err := worker.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if previewRecoveries == 2 && n == 0 {
			event, revision := expireM1PartialRun(t, f, backend, task, video)
			quote, receipt = confirmM1WaitRemainderWithKey(t, f, task, event, revision, "resume-storyboard-production", "4")
			runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryKind)
			expectedCurrentAttempts--
		}
	}
	runM1Stage(t, backend, worker.Handlers, workflow.TaskWaitRecoveryCompose)
	if err := worker.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status, phase, version string
	var keyframes int
	var tasks, attempts int
	var charged, oldCharge int64
	if err := f.db.QueryRow(`SELECT t.status,s.phase,w.id::text,
 (SELECT count(*) FROM creation_stage_outputs o WHERE o.workspace_id=t.workspace_id AND o.task_id=t.id AND o.kind='keyframe'),
 (SELECT count(*) FROM creation_video_tasks WHERE workspace_id=t.workspace_id),
 (SELECT count(*) FROM ai_attempts a WHERE a.workspace_id=t.workspace_id AND a.run_id=s.run_id AND a.capability_code='video.image_to_video'),
 (SELECT COALESCE(sum(a.charged),0) FROM billing_settlement_actions a WHERE a.workspace_id=t.workspace_id AND a.unit_id=$3 AND a.kind='complete'),
 (SELECT COALESCE(sum(a.charged),0) FROM billing_settlement_actions a WHERE a.workspace_id=t.workspace_id AND a.unit_id=$4 AND a.kind='complete')
 FROM creation_video_tasks t JOIN creation_task_execution_scopes s ON s.workspace_id=t.workspace_id AND s.root_job_id=t.execution_scope_id
 JOIN work_versions w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id AND w.run_id=s.run_id
 WHERE t.workspace_id=$1 AND t.id=$2`, f.wid, task, receipt.UnitID, budget.BaseUnitID).Scan(&status, &phase, &version, &keyframes, &tasks, &attempts, &charged, &oldCharge); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" || phase != "production" || tasks != 1 || attempts != expectedCurrentAttempts || posts != shots || charged != quote.MaxCredits || oldCharge != previewCharge || keyframes != shots {
		t.Fatal("unexpected production, task, preview, or funding facts", status, phase, tasks, attempts, posts, charged)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), f.wid, version)
		if err != nil {
			return err
		}
		if view.Output == nil {
			return kernel.ErrNotFound
		}
		return f.service.authorizeWorkFunding(ctx, tx, creationstore.New(tx, creationstore.References{}), view.Version, *view.Output, true)
	}); err != nil {
		t.Fatal("final output did not recognize recovered funding", err)
	}
	inspection, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, f.project, version)
	if err != nil || inspection.Window == nil || inspection.Window.StartMS != 0 || inspection.Window.EndMS != 6000 {
		t.Fatal("recovered final could not be inspected over the original duration", inspection, err)
	}
}

func updateWaitProductionDocument(t *testing.T, f admissionFixture, doc creation.StoryboardDocument) creation.StoryboardDocument {
	t.Helper()
	ctx := context.Background()
	updated, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content})
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: updated.Revision, ExpectedProjectRevision: updated.ProjectRevision})
	if err != nil {
		t.Fatal(err)
	}
	return confirmed
}
