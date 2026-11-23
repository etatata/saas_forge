package application

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
)

func TestMarketingRegenerationQueuesOneScopeAndReplays(t *testing.T) {
	for _, scenario := range []struct {
		name, failedJobKind                             string
		riskClosure, expirePaidPreview, resolvePaidRisk bool
	}{
		{name: "completed"},
		{name: "expired single frame", failedJobKind: workflow.RegenerationKeyframeKind},
		{name: "paid preview expires again", failedJobKind: workflow.RegenerationKeyframeKind, expirePaidPreview: true},
		{name: "root failed before graph", failedJobKind: workflow.MarketingRegenerationKind},
		{name: "risk closed single frame", failedJobKind: workflow.RegenerationKeyframeKind, riskClosure: true},
		{name: "paid frame releases after risk resolves", resolvePaidRisk: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			verifyMarketingRegeneration(t, scenario.failedJobKind, scenario.riskClosure, scenario.expirePaidPreview, scenario.resolvePaidRisk)
		})
	}
}

func verifyMarketingRegeneration(t *testing.T, failedJobKind string, riskClosure, expirePaidPreview, resolvePaidRisk bool) {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated decoder not configured")
	}
	f, admitted, cfg := m1GenerationFixture(t)
	cfg.Validator = filevault.DockerValidator{Image: image}
	if failedJobKind == "" {
		// This synthetic budget includes the initial preview and both paid
		// paths in one task. Live execution keeps its configured limit.
		cfg.Budget.MaxCalls = 14
	}
	cfg.TrackTaskWaits = failedJobKind != ""
	if riskClosure || resolvePaidRisk {
		cfg.ScriptTimeout, cfg.ImageTimeout, cfg.VideoWait = time.Second, time.Second, time.Second
		cfg.Controls.ExternalWait, cfg.Controls.RiskWait = time.Second, 1500*time.Millisecond
	}
	var syntheticVideo []byte
	if failedJobKind == workflow.RegenerationKeyframeKind && !riskClosure {
		cfg.Budget.MaxCalls = cfg.Budget.InitialCalls + 6
		cfg.Composition = &media.CompositionRenderConfig{
			Directory: filepath.Join(t.TempDir(), "compose"), Image: image, Timeout: 45 * time.Second,
			MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20,
		}
		var err error
		syntheticVideo, err = syntheticBlueVideoDuration(t, image, "6")
		if err != nil {
			t.Fatal(err)
		}
	}
	provider := m1PreviewClient(t)
	scriptCalls, frameCalls := 0, 0
	videoCalls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(request *http.Request) (*http.Response, error) {
		if syntheticVideo != nil {
			var body string
			switch {
			case strings.Contains(request.URL.Path, "video-synthesis"):
				videoCalls++
				body = `{"request_id":"paid-preview-video-submission","output":{"task_id":"paid-preview-video","task_status":"PENDING"}}`
			case strings.Contains(request.URL.Path, "/tasks/paid-preview-video"):
				body = `{"output":{"task_id":"paid-preview-video","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/paid-preview.mp4"},"usage":{"duration":6,"input_video_duration":0,"output_video_duration":6,"video_count":1,"SR":720}}`
			case strings.HasSuffix(request.URL.Path, "/paid-preview.mp4"):
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(syntheticVideo))}, nil
			}
			if body != "" {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		unknownFrame := riskClosure && frameCalls == 2 || resolvePaidRisk && frameCalls == 3
		if unknownFrame && request.Method == http.MethodPost && !strings.Contains(request.URL.Path, "text-generation") {
			frameCalls++
			return nil, io.ErrUnexpectedEOF
		}
		out, err := provider.Transport.RoundTrip(request)
		if err != nil || request.Method != http.MethodPost {
			return out, err
		}
		raw, err := io.ReadAll(out.Body)
		_ = out.Body.Close()
		if err != nil {
			return nil, err
		}
		body := string(raw)
		if strings.Contains(request.URL.Path, "text-generation") {
			scriptCalls++
			body = strings.ReplaceAll(body, "synthetic-script-request", "synthetic-script-"+strconv.Itoa(scriptCalls))
		} else {
			frameCalls++
			body = strings.ReplaceAll(body, "synthetic-preview-image", "synthetic-frame-"+strconv.Itoa(frameCalls))
		}
		out.Body = io.NopCloser(strings.NewReader(body))
		return out, nil
	})}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range runtime.Handlers {
		execute := runtime.Handlers[i].Execute
		runtime.Handlers[i].Execute = func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
			out, err := execute(ctx, in)
			if err == nil && out.Deferral != nil && !riskClosure && !resolvePaidRisk {
				t.Fatalf("%s deferred: %+v", in.Job.Kind, out.Deferral)
			}
			return out, err
		}
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	ctx := context.Background()
	for _, kind := range []string{"stage_start", "keyframe"} {
		runM1Stage(t, backend, runtime.Handlers, kind)
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || !preview.ProductionConfirmable || preview.Script == nil {
		t.Fatalf("could not prepare original preview: %+v, %v", preview, err)
	}
	doc, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{
		SubjectType: "file", SubjectID: preview.Keyframes[0].FileVersionID, RightsBasis: "synthetic",
		Purpose: "marketing", Scope: "workspace", Region: "CN", EvidenceRef: "synthetic-preview-keyframe",
		StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	start := func(output, key string) (MarketingRegenerationReceipt, error) {
		return f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, billing.RegenerateScriptAndStoryboard, output, key)
	}
	type submission struct {
		receipt MarketingRegenerationReceipt
		key     string
		err     error
	}
	results := make(chan submission, 2)
	for _, key := range []string{"first", "competing-action"} {
		go func() {
			receipt, err := start(preview.Script.OutputID, key)
			results <- submission{receipt: receipt, key: key, err: err}
		}()
	}
	winner, rejected := <-results, <-results
	if winner.err != nil {
		winner, rejected = rejected, winner
	}
	first := winner.receipt
	if winner.err != nil || first.VideoTaskID != admitted.VideoTaskID || first.ScopeID == "" || first.ScopeID == preview.rootJobID || !errors.Is(rejected.err, kernel.ErrConflict) {
		t.Fatalf("expected one regeneration scope on the original task: %+v, %+v", winner, rejected)
	}
	again, err := start(preview.Script.OutputID, winner.key)
	if err != nil || again != first {
		t.Fatalf("original action should return its scope: %+v, %v", again, err)
	}
	if _, err := start(preview.Script.OutputID, "stale"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("a stale action opened another scope: %v", err)
	}
	current, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || current.rootJobID != first.ScopeID || current.Status != "queued" || current.ProductionConfirmable {
		t.Fatalf("task preview did not follow the new scope: %+v, %v", current, err)
	}
	executePreview := func(receipt MarketingRegenerationReceipt) MarketingStagePreview {
		t.Helper()
		for _, kind := range []string{workflow.MarketingRegenerationKind, workflow.RegenerationKeyframeKind} {
			runM1Stage(t, backend, runtime.Handlers, kind)
			if err := runtime.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
		}
		next, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
		if err != nil || next.rootJobID != receipt.ScopeID || (!next.ProductionConfirmable && !next.ProductionRequoteNeeded) || next.Script == nil || len(next.Keyframes) != 1 {
			t.Fatalf("regenerated preview did not publish exact outputs: %+v, %v", next, err)
		}
		return next
	}
	joint := executePreview(first)
	if joint.Script.OutputID == preview.Script.OutputID || joint.Keyframes[0].FileVersionID == preview.Keyframes[0].FileVersionID ||
		scriptCalls != 2 || frameCalls != 2 {
		t.Fatalf("joint scope failed to replace both outputs, script calls %d and frame calls %d", scriptCalls, frameCalls)
	}
	if joint.Regenerated == nil || joint.Regenerated.TargetShotID != "" ||
		*joint.Regenerated.Content.Shots[0].KeyframeVersionID != joint.Keyframes[0].FileVersionID {
		t.Fatal("regenerated storyboard does not carry the exact new keyframe")
	}
	oneFrame, err := f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID,
		billing.RegenerateKeyframe, joint.Keyframes[0].OutputID, "one-frame")
	if err != nil {
		t.Fatalf("automatic rebuild consumed the separate frame allowance: %v", err)
	}
	if failedJobKind != "" {
		if failedJobKind == workflow.RegenerationKeyframeKind {
			runM1Stage(t, backend, runtime.Handlers, workflow.MarketingRegenerationKind)
		}
		if riskClosure {
			closeUnknownRegeneration(t, backend, runtime)
			assertClosedRegenerationCannotBypassWait(t, f, admitted.VideoTaskID)
		} else {
			failRegenerationJob(t, backend, runtime, failedJobKind)
		}
		if failedJobKind == workflow.MarketingRegenerationKind {
			view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
			if err != nil || view.Status != "failed" || view.ProductionConfirmable {
				t.Fatalf("failed root must remain closed: %+v, %v", view, err)
			}
			return
		}
		quote := assertExpiredRegenerationReturnsToPreviousPreview(t, f, admitted.VideoTaskID, joint, oneFrame, !riskClosure)
		if !riskClosure {
			paid, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.ID, "confirm-after-expiry")
			if err != nil || paid.VideoTaskID != admitted.VideoTaskID || paid.ScopeID == oneFrame.ScopeID {
				t.Fatalf("confirmation did not create an explicit new scope on the expired task: %+v, %v", paid, err)
			}
			next := executePreview(paid)
			if next.Script.OutputID != joint.Script.OutputID || next.Keyframes[0].OutputID == joint.Keyframes[0].OutputID || scriptCalls != 2 || frameCalls != 3 {
				t.Fatal("paid restart rebuilt a different subset", next, scriptCalls, frameCalls)
			}
			assertPaidRegenerationCharge(t, f, quote)
			productionQuote, production := confirmProductionFromPaidPreview(t, f, admitted.VideoTaskID, next, expirePaidPreview)
			for _, kind := range []string{workflow.TaskWaitRecoveryKind, workflow.TaskWaitRecoveryVideo, workflow.TaskWaitRecoveryCompose} {
				runM1Stage(t, backend, runtime.Handlers, kind)
				if err := runtime.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
			}
			var status string
			var videoCharge int64
			if err := f.db.QueryRow(`SELECT t.status, (SELECT COALESCE(sum(a.charged),0)
			 FROM billing_settlement_actions a WHERE a.workspace_id=t.workspace_id AND a.unit_id=$3)
			 FROM creation_video_tasks t WHERE workspace_id=$1 AND id=$2`, f.wid, admitted.VideoTaskID, production.UnitID).Scan(&status, &videoCharge); err != nil {
				t.Fatal(err)
			}
			if status != "succeeded" || videoCalls != 1 || scriptCalls != 2 || frameCalls != 3 || videoCharge != productionQuote.MaxCredits {
				t.Fatalf("production did not reuse the paid preview: status %s, calls %d/%d/%d, charge %d", status, scriptCalls, frameCalls, videoCalls, videoCharge)
			}
		}
		return
	}
	individual := executePreview(oneFrame)
	if individual.Script.OutputID != joint.Script.OutputID || individual.Keyframes[0].FileVersionID == joint.Keyframes[0].FileVersionID ||
		scriptCalls != 2 || frameCalls != 3 {
		t.Fatalf("single-frame scope changed more than its selected frame, script calls %d and frame calls %d", scriptCalls, frameCalls)
	}
	if individual.Regenerated == nil || individual.Regenerated.TargetShotID != individual.Keyframes[0].ShotID {
		t.Fatal("single-frame result does not identify its editable target")
	}
	publishMarketingPlanRegeneration(t, f)
	if _, err := f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, admitted.VideoTaskID,
		billing.RegenerateKeyframe, individual.Keyframes[0].OutputID, "another-frame"); !errors.Is(err, billing.ErrAdditionalQuoteRequired) {
		t.Fatalf("single-frame regeneration bypassed its frozen cap: %v", err)
	}
	requester := createMemberFeeActor(t, f, "paid-preview-member@example.test", "member")
	confirmer := f.session
	if resolvePaidRisk {
		confirmer = requester
	} else {
		if err := setMemberFeeTestLimits(ctx, f, requester.UserID, 0); err != nil {
			t.Fatal(err)
		}
	}
	quoteIncrement := func(key string) (MarketingRegenerationQuote, error) {
		return f.service.QuoteMarketingPreviewRegeneration(ctx, requester, f.wid, f.project, admitted.VideoTaskID,
			billing.RegenerateKeyframe, individual.Keyframes[0].OutputID, key)
	}
	quote, err := quoteIncrement("extra-frame-quote")
	if err != nil || len(quote.Lines) != 1 || quote.Lines[0].CapabilityCode != "image.generate" || quote.Lines[0].Quantity != "1" || quote.Status != "open" {
		t.Fatalf("expected a draft quote for just the selected frame: %+v, %v", quote, err)
	}
	var originalVersion string
	var matchesOriginal bool
	if err := f.db.QueryRow(`SELECT b.document#>>'{parameterSnapshot,marketing_regeneration,version}',
	 b.document->'parameterSnapshot'=u.quote_snapshot->'parameterSnapshot'
	 FROM billing_marketing_budgets b JOIN billing_units u ON u.workspace_id=b.workspace_id
	 WHERE b.workspace_id=$1 AND b.video_task_id=$2 AND u.business_key=$3`, f.wid, admitted.VideoTaskID, "quote:"+quote.ID).Scan(&originalVersion, &matchesOriginal); err != nil {
		t.Fatal(err)
	}
	if originalVersion != "1" || !matchesOriginal {
		t.Fatalf("re-publishing operator parameters changed the original allowance or its incremental quote: version=%s snapshot reused=%t", originalVersion, matchesOriginal)
	}
	replayed, err := quoteIncrement("extra-frame-quote")
	if err != nil || replayed.ID != quote.ID || replayed.ExpiresAt != quote.ExpiresAt {
		t.Fatalf("increment quote replay changed the quote or deadline: %+v, %v", replayed, err)
	}
	var payments, included int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_ledger WHERE kind='generation_settle'),
		(SELECT count(*) FROM billing_settlement_actions WHERE document->'Fact'->>'Reason'='included_regeneration' AND charged=0)`).Scan(&payments, &included); err != nil {
		t.Fatal(err)
	}
	if payments != 2 || included != 3 {
		t.Fatalf("original payments %d, expected 2. Included receipts %d, expected 3", payments, included)
	}
	if !resolvePaidRisk {
		if _, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, requester, f.wid, f.project,
			admitted.VideoTaskID, quote.ID, "member-over-limit"); !errors.Is(err, billing.ErrMemberFeeLimit) {
			t.Fatalf("paid regeneration bypassed the member fee limit: %v", err)
		}
	}
	other := createMemberFeeActor(t, f, "paid-preview-other-member@example.test", "member")
	if _, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, other, f.wid, f.project,
		admitted.VideoTaskID, quote.ID, "foreign-member-confirm"); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("another member could confirm the requester's paid regeneration: %v", err)
	}
	assertRegenerationConfirmationRollsBack(t, f, admitted.VideoTaskID, quote)
	if _, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project,
		admitted.VideoTaskID, quote.ID, "one-frame"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("an included action key cannot confirm a paid quote: %v", err)
	}
	paid, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, confirmer, f.wid, f.project,
		admitted.VideoTaskID, quote.ID, "confirm-extra-frame")
	if err != nil || paid.VideoTaskID != admitted.VideoTaskID || paid.ScopeID == individual.rootJobID {
		t.Fatalf("paid confirmation should queue a distinct scope on the original task: %+v, %v", paid, err)
	}
	receipt, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, confirmer, f.wid, f.project,
		admitted.VideoTaskID, quote.ID, "confirm-extra-frame")
	if err != nil || receipt != paid {
		t.Fatalf("paid confirmation replay changed the scope: %+v, %v", receipt, err)
	}
	if _, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, confirmer, f.wid, f.project,
		admitted.VideoTaskID, quote.ID, "new-key-same-quote"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("new key consumed the confirmed quote: %v", err)
	}
	if resolvePaidRisk {
		runM1Stage(t, backend, runtime.Handlers, workflow.MarketingRegenerationKind)
		job := closeUnknownRegeneration(t, backend, runtime)
		resolvePaidFrameFailure(t, f, runtime, job, quote)
		return
	}
	paidPreview := executePreview(paid)
	if paidPreview.Script.OutputID != individual.Script.OutputID || paidPreview.Keyframes[0].OutputID == individual.Keyframes[0].OutputID || scriptCalls != 2 || frameCalls != 4 {
		t.Fatalf("paid scope should only regenerate the selected frame: script calls %d, frame calls %d", scriptCalls, frameCalls)
	}
	assertPaidRegenerationCharge(t, f, quote)
	includedJoint, err := start(paidPreview.Script.OutputID, "remaining-included-joint")
	if err != nil {
		t.Fatal("paid frame consumed the remaining included joint action", err)
	}
	beforeJoint := executePreview(includedJoint)
	jointQuote, err := f.service.QuoteMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project, admitted.VideoTaskID,
		billing.RegenerateScriptAndStoryboard, beforeJoint.Script.OutputID, "extra-joint-quote")
	if err != nil || len(jointQuote.Lines) != 1 || jointQuote.Lines[0].CapabilityCode != "script.generate" {
		t.Fatalf("joint action should quote one script from the frozen price: %+v, %v", jointQuote, err)
	}
	paidJoint, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project,
		admitted.VideoTaskID, jointQuote.ID, "confirm-extra-joint")
	if err != nil {
		t.Fatal("confirm paid joint regeneration", err)
	}
	both := executePreview(paidJoint)
	if both.Script.OutputID == beforeJoint.Script.OutputID || both.Keyframes[0].OutputID == beforeJoint.Keyframes[0].OutputID || scriptCalls != 4 || frameCalls != 6 {
		t.Fatal("paid joint regeneration did not replace both outputs", scriptCalls, frameCalls)
	}
	assertPaidRegenerationCharge(t, f, jointQuote)
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_ledger WHERE kind='generation_settle'`).Scan(&payments); err != nil {
		t.Fatal(err)
	}
	if payments != 4 {
		t.Fatalf("only the two paid increment lines should add charges, got %d settlement entries", payments)
	}
	failed, err := f.service.QuoteMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project, admitted.VideoTaskID,
		billing.RegenerateKeyframe, both.Keyframes[0].OutputID, "extra-frame-fail-quote")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ConfirmMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project,
		admitted.VideoTaskID, failed.ID, "confirm-extra-frame-fail"); err != nil {
		t.Fatal(err)
	}
	failRegenerationJob(t, backend, runtime, workflow.MarketingRegenerationKind)
	var released, charged int64
	if err := f.db.QueryRow(`SELECT COALESCE(sum(a.released),0),COALESCE(sum(a.charged),0)
	 FROM billing_units u LEFT JOIN billing_settlement_actions a ON a.workspace_id=u.workspace_id AND a.unit_id=u.id
	 WHERE u.workspace_id=$1 AND u.business_key=$2`, f.wid, "quote:"+failed.ID).Scan(&released, &charged); err != nil {
		t.Fatal(err)
	}
	if charged != 0 || released != failed.MaxCredits {
		t.Fatalf("failed root before submission held or charged the new credits: charged %d released %d", charged, released)
	}
}

func confirmProductionFromPaidPreview(t *testing.T, f admissionFixture, task string, preview MarketingStagePreview, expire bool) (billing.Quote, workflow.TaskWaitRecoveryReceipt) {
	t.Helper()
	ctx := context.Background()
	doc, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if err != nil {
		t.Fatal(err)
	}
	doc.Content = preview.Regenerated.Content
	_, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{
		SubjectType: "file", SubjectID: preview.Keyframes[0].FileVersionID, RightsBasis: "synthetic",
		Purpose: "marketing", Scope: "workspace", Region: "CN", EvidenceRef: "synthetic-paid-frame",
		StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{
		ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content,
	})
	if err != nil {
		t.Fatal("save paid frame", err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, saved.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, saved.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	confirmed, err := f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: saved.Revision, ExpectedProjectRevision: saved.ProjectRevision})
	if err != nil {
		t.Fatal("confirm paid frame", err)
	}
	var secondExpiry string
	if expire {
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var wait string
			var deadline time.Time
			err := tx.QueryRowContext(ctx, `SELECT w.id::text,w.expires_at FROM creation_task_waits w
			 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id AND t.outcome_revision=w.task_revision
			 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.scope_id=$3 AND w.kind='storyboard'`, f.wid, task, preview.rootJobID).Scan(&wait, &deadline)
			if err != nil {
				return err
			}
			return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, wait)
		}); err != nil {
			t.Fatal("expire the paid preview's storyboard wait", err)
		}
		if err := f.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events
		 WHERE workspace_id=$1 AND video_task_id=$2 AND scope_id=$3 AND status='user_not_continued'`, f.wid, task, preview.rootJobID).Scan(&secondExpiry); err != nil {
			t.Fatal(err)
		}
	}
	offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task)
	if err != nil || offer.Capability != "video.image_to_video" || offer.StoryboardRevision != confirmed.Revision {
		t.Fatalf("new preview should offer production from the released video line: %+v, %v", offer, err)
	}
	if secondExpiry != "" && offer.ExpiryEventID != secondExpiry {
		t.Fatalf("repeated expiry must use the current wait: got %s, want %s", offer.ExpiryEventID, secondExpiry)
	}
	quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, offer.ExpiryEventID,
		offer.ProjectRevision, offer.StoryboardRevision, "production-after-paid-frame")
	if err != nil {
		t.Fatal("quote production after paid frame", err)
	}
	receipt, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "confirm-production-after-paid-frame")
	if err != nil || receipt.TaskID != task || receipt.RootJobID == preview.rootJobID {
		t.Fatalf("production should queue on the original task with its own funding: %+v, %v", receipt, err)
	}
	if replay, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "confirm-production-after-paid-frame"); err != nil || replay != receipt {
		t.Fatalf("production confirmation replay changed the queued scope: %+v, %v", replay, err)
	}
	return quote, receipt
}

func assertPaidRegenerationCharge(t *testing.T, f admissionFixture, quote MarketingRegenerationQuote) {
	t.Helper()
	var paidReserved, paidCharged int64
	if err := f.db.QueryRow(`SELECT r.amount, COALESCE((SELECT sum(a.charged) FROM billing_settlement_actions a WHERE a.workspace_id=u.workspace_id AND a.unit_id=u.id),0)
		FROM billing_units u JOIN billing_reservations r ON r.workspace_id=u.workspace_id AND r.billing_unit_id=u.id
		WHERE u.workspace_id=$1 AND u.business_key=$2`, f.wid, "quote:"+quote.ID).Scan(&paidReserved, &paidCharged); err != nil {
		t.Fatal(err)
	}
	if paidReserved != quote.MaxCredits || paidCharged != quote.MaxCredits {
		t.Fatalf("expected exact isolated charge %d, got reserved %d and charged %d", quote.MaxCredits, paidReserved, paidCharged)
	}
}

func assertRegenerationConfirmationRollsBack(t *testing.T, f admissionFixture, task string, quote MarketingRegenerationQuote) {
	t.Helper()
	_, err := f.db.Exec(`CREATE FUNCTION test_fail_paid_regeneration() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
		IF NEW.funding_unit_id IS NOT NULL THEN RAISE EXCEPTION 'test failed to write regeneration receipt'; END IF;
		RETURN NEW;
	END $$;
	CREATE TRIGGER test_fail_paid_regeneration BEFORE INSERT ON billing_marketing_preview_regenerations
	 FOR EACH ROW EXECUTE FUNCTION test_fail_paid_regeneration()`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := f.db.Exec(`DROP TRIGGER test_fail_paid_regeneration ON billing_marketing_preview_regenerations; DROP FUNCTION test_fail_paid_regeneration()`); err != nil {
			t.Error(err)
		}
	}()
	_, err = f.service.ConfirmMarketingPreviewRegeneration(context.Background(), f.session, f.wid, f.project,
		task, quote.ID, "confirm-extra-frame")
	if err == nil || !strings.Contains(err.Error(), "test failed to write regeneration receipt") {
		t.Fatalf("expected a write failure after reserving and starting the run, got %v", err)
	}
	var status, taskStatus string
	var reservations, runs int
	if err := f.db.QueryRow(`SELECT u.quote_status,t.status,
	 (SELECT count(*) FROM billing_reservations r WHERE r.workspace_id=u.workspace_id AND r.billing_unit_id=u.id),
	 (SELECT count(*) FROM workflow_runs w WHERE w.workspace_id=u.workspace_id AND w.billing_unit_id=u.id)
	 FROM billing_units u JOIN creation_video_tasks t ON t.workspace_id=u.workspace_id
	 WHERE u.workspace_id=$1 AND u.business_key=$2 AND t.id=$3`, f.wid, "quote:"+quote.ID, task).Scan(&status, &taskStatus, &reservations, &runs); err != nil {
		t.Fatal(err)
	}
	if status != "open" || taskStatus != "awaiting_confirmation" || reservations != 0 || runs != 0 {
		t.Fatalf("failed confirmation changed quote %s, task %s, reservations %d or runs %d", status, taskStatus, reservations, runs)
	}
}

func closeUnknownRegeneration(t *testing.T, backend WorkflowExecutionBackend, runtime *M1MarketingRuntime) workflow.LeasedJob {
	t.Helper()
	ctx := context.Background()
	var stage WorkflowStageHandler
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind == workflow.RegenerationKeyframeKind {
			stage = handler
			break
		}
	}
	if stage.Execute == nil {
		t.Fatal("single-frame handler was not registered")
	}
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{stage.Route}, time.Minute)
	if err != nil || !found {
		t.Fatal("single-frame job was not ready", found, err)
	}
	input, err := backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	result, err := stage.Execute(ctx, input)
	if err != nil || result.Deferral == nil || result.Deferral.Reason != "reconciling" {
		t.Fatal("unknown submission did not enter reconciliation", result, err)
	}
	if err := backend.(WorkflowDeferralBackend).Defer(ctx, job, kernel.NewID(), *result.Deferral); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1600 * time.Millisecond)
	if err := runtime.Reconcile(ctx); !errors.Is(err, errM1GenerationSuspended) {
		t.Fatal("risk-closed generation did not suspend", err)
	}
	return job
}

func resolvePaidFrameFailure(t *testing.T, f admissionFixture, runtime *M1MarketingRuntime, job workflow.LeasedJob, quote MarketingRegenerationQuote) {
	t.Helper()
	ctx := context.Background()
	balanceEffects := func() (released, charged int64, receipts int) {
		t.Helper()
		err := f.db.QueryRow(`SELECT COALESCE(sum(a.released),0),COALESCE(sum(a.charged),0),
		 (SELECT count(*) FROM creation_task_control_receipts r
		  JOIN ai_execution_control_outbox o ON o.event_id=r.source_event_id
		  JOIN ai_attempts attempt ON attempt.workspace_id=o.workspace_id AND attempt.id=o.attempt_id
		  WHERE attempt.workspace_id=$1 AND attempt.job_id=$3 AND o.kind='risk_closed')
		 FROM billing_units u LEFT JOIN billing_settlement_actions a ON a.workspace_id=u.workspace_id AND a.unit_id=u.id
		 WHERE u.workspace_id=$1 AND u.business_key=$2`, f.wid, "quote:"+quote.ID, job.JobID).Scan(&released, &charged, &receipts)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if released, charged, receipts := balanceEffects(); released != 0 || charged != 0 || receipts != 1 {
		t.Fatalf("unknown paid attempt should hold funds with one close receipt: %d %d %d", released, charged, receipts)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		attempt, found, err := store.FindAttempt(ctx, f.wid, job.JobID, 1)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		at, err := store.ControlNow(ctx)
		if err != nil {
			return err
		}
		external := "synthetic-late-paid-frame"
		if _, err := ai.RecordExternalIdentityTx(ctx, store, f.wid, attempt.ID, external, at); err != nil {
			return err
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "failed", ExternalID: external, ObservedAt: at})
	}); err != nil {
		t.Fatal("record definite late provider failure", err)
	}
	for range 2 {
		if err := runtime.Reconcile(ctx); !errors.Is(err, errM1GenerationSuspended) {
			t.Fatal("late failure should preserve the merchant task's closed scope", err)
		}
	}
	if released, charged, receipts := balanceEffects(); released != quote.MaxCredits || charged != 0 || receipts != 1 {
		t.Fatalf("definite late failure should release the paid reservation once: %d %d %d", released, charged, receipts)
	}
}

func assertClosedRegenerationCannotBypassWait(t *testing.T, f admissionFixture, task string) {
	t.Helper()
	for _, check := range []struct{ status, expected string }{
		{"running", "TASK_CONTROL_SCOPE_CLOSED"},
		{"user_not_continued", "TASK_OUTCOME_EVENT_MISSING"},
	} {
		_, err := f.db.Exec(`UPDATE creation_video_tasks SET status=$1,outcome_revision=outcome_revision+1 WHERE workspace_id=$2 AND id=$3`, check.status, f.wid, task)
		if err == nil || !strings.Contains(err.Error(), check.expected) {
			t.Fatalf("unexpected result for direct transition to %s: %v", check.status, err)
		}
	}
}

func failRegenerationJob(t *testing.T, backend WorkflowExecutionBackend, runtime *M1MarketingRuntime, kind string) {
	t.Helper()
	ctx := context.Background()
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: kind}}, time.Minute)
	if err != nil || !found {
		t.Fatal("expected a regeneration job", kind, found, err)
	}
	if err := backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "failed", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
}

func assertExpiredRegenerationReturnsToPreviousPreview(t *testing.T, f admissionFixture, task string, previous MarketingStagePreview, receipt MarketingRegenerationReceipt, released bool) MarketingRegenerationQuote {
	t.Helper()
	ctx := context.Background()
	expireM1CurrentRecoveryWait(t, f, task)
	view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, task)
	if err != nil || view.Status != "ready" || view.ProductionConfirmable || view.Script == nil || *view.Script != *previous.Script || len(view.Keyframes) != 1 || view.Keyframes[0] != previous.Keyframes[0] {
		t.Fatalf("expired action must return the exact previous preview as read-only: %+v, %v", view, err)
	}
	if view.KeyframeRequoteAvailable != released {
		t.Fatalf("release availability should reflect settled funding: released %t, view %+v", released, view)
	}
	if view.Regenerated == nil || view.Regenerated.TargetShotID != previous.Regenerated.TargetShotID ||
		*view.Regenerated.Content.Shots[0].KeyframeVersionID != previous.Keyframes[0].FileVersionID {
		t.Fatalf("previous generated preview cannot be adopted into the storyboard draft: %+v", view.Regenerated)
	}
	if raw, err := f.service.ReadMarketingPreviewKeyframe(ctx, f.session, f.wid, f.project, task, previous.Keyframes[0].OutputID); err != nil || len(raw) == 0 {
		t.Fatal("previous preview image was inaccessible", err)
	}
	if again, err := f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, task, billing.RegenerateKeyframe, previous.Keyframes[0].OutputID, "one-frame"); err != nil || again != receipt {
		t.Fatal("expired action did not replay its original receipt", again, err)
	}
	if _, err := f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, task, billing.RegenerateKeyframe, previous.Keyframes[0].OutputID, "explicit-new-action"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("new action bypassed the expired funding gate", err)
	}
	quote, err := f.service.QuoteMarketingPreviewRegeneration(ctx, f.session, f.wid, f.project, task,
		billing.RegenerateKeyframe, previous.Keyframes[0].OutputID, "quote-after-expiry")
	if !released {
		if !errors.Is(err, ErrMarketingPreviewNotReady) {
			t.Fatalf("unreleased funding allowed a new quote: %+v, %v", quote, err)
		}
	} else if err != nil || len(quote.Lines) != 1 || quote.Lines[0].CapabilityCode != "image.generate" || quote.Lines[0].Quantity != "1" {
		t.Fatalf("new action should quote one frame using the previous complete preview: %+v, %v", quote, err)
	}
	var status string
	var actions, charges int
	if err := f.db.QueryRow(`SELECT status, (SELECT count(*) FROM billing_marketing_preview_regenerations),
		(SELECT count(*) FROM billing_ledger WHERE kind='generation_settle') FROM creation_video_tasks WHERE id=$1`, task).Scan(&status, &actions, &charges); err != nil {
		t.Fatal(err)
	}
	if status != "user_not_continued" || actions != 2 || charges != 2 {
		t.Fatalf("reading or replaying changed the expired task: status %s, actions %d, charges %d", status, actions, charges)
	}
	return quote
}
