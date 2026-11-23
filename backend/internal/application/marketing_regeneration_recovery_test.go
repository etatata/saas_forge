package application

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
)

func TestM1ExpiredFrameRegenerationQuotesOnlyProductionFromCompletePreview(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	f, admitted, cfg := m1GenerationFixture(t)
	cfg.Client = m1PreviewClient(t)
	cfg.Validator = filevault.DockerValidator{Image: image}
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image,
		Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	ctx := context.Background()
	for _, kind := range []string{"stage_start", "keyframe"} {
		runM1Stage(t, backend, runtime.Handlers, kind)
		if err := runtime.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	task := admitted.VideoTaskID
	doc := prepareM1ProductionDocument(t, f)
	view, err := f.service.ReadMarketingStagePreview(ctx, f.session, f.wid, f.project, task)
	if err != nil || len(view.Keyframes) != 1 {
		t.Fatalf("missing complete preview: %+v %v", view, err)
	}
	regeneration, err := f.service.RegenerateMarketingPreview(ctx, f.session, f.wid, f.project, task, billing.RegenerateKeyframe, view.Keyframes[0].OutputID, "regenerate-before-expiry")
	if err != nil {
		t.Fatal(err)
	}
	runM1Stage(t, backend, runtime.Handlers, workflow.MarketingRegenerationKind)
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: workflow.RegenerationKeyframeKind}}, time.Minute)
	if err != nil || !found {
		t.Fatal("regeneration frame was not queued", found, err)
	}
	if err := backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "failed", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	event, _ := expireM1CurrentRecoveryWait(t, f, task)
	offer, err := f.service.ReadTaskWaitRecoveryOffer(ctx, f.session, f.wid, f.project, task)
	if err != nil || offer.ExpiryEventID != event || offer.StoryboardRevision != doc.Revision || offer.Capability != "video.image_to_video" || offer.Quantity != "6" {
		t.Fatalf("recovery should quote only the remaining video from the last complete preview: %+v %v", offer, err)
	}
	quote, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, event, offer.ProjectRevision, doc.Revision, "quote-production-after-regeneration")
	if err != nil || quote.MaxCredits <= 0 {
		t.Fatalf("quote included work outside the remaining production: %+v %v", quote, err)
	}
	receipt, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, f.wid, f.project, task, quote.ID, "confirm-production-after-regeneration")
	if err != nil || receipt.TaskID != task || receipt.RootJobID == regeneration.ScopeID {
		t.Fatalf("recovery must register production on the original task: %+v %v", receipt, err)
	}
	job = runM1Stage(t, backend, runtime.Handlers, workflow.TaskWaitRecoveryKind)
	if job.JobID != receipt.RootJobID {
		t.Fatalf("worker did not take the authorized recovery root: %+v", job)
	}
	var videos, previews, originalCharges int
	if err := f.db.QueryRow(`SELECT
	 (SELECT count(*) FROM workflow_jobs WHERE run_id=$1 AND kind='wait_recovery_video'),
	 (SELECT count(*) FROM workflow_jobs WHERE run_id=$1 AND kind IN ('keyframe','regeneration_keyframe','wait_recovery_keyframe')),
	 (SELECT count(*) FROM billing_ledger WHERE kind='generation_settle')`, receipt.RunID).Scan(&videos, &previews, &originalCharges); err != nil {
		t.Fatal(err)
	}
	if videos != 1 || previews != 0 || originalCharges != 2 {
		t.Fatalf("production recovery jobs or historical charges changed: videos %d, preview jobs %d, charges %d", videos, previews, originalCharges)
	}
}
