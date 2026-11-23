package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type compositionApplicationFixture struct {
	admissionFixture
	objects      *filevault.LocalStore
	plan         media.CompositionPlan
	version      media.WorkVersion
	handler      WorkflowStageHandler
	backend      WorkflowExecutionBackend
	license      assets.License
	inputVersion string
}

func compositionAppFixture(t *testing.T, logical ...bool) compositionApplicationFixture {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("TEST_MEDIA_IMAGE not configured")
	}
	f, quote, _, _ := confirmationFixture(t)
	ctx := context.Background()
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatal(err)
	}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, filevault.DockerValidator{Image: image}, f.now)
	command := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", image, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10", "-t", "1", "-an", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1")
	raw, err := command.Output()
	if err != nil {
		t.Fatal("synthetic source unavailable", err)
	}
	sum := sha256.Sum256(raw)
	u, err := f.service.assets.Create(ctx, f.session, f.wid, assets.Input{Name: "composition-source.mp4", ContentType: "video/mp4", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, "composition-source")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	u, err = f.service.assets.Complete(ctx, f.session, f.wid, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	license, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: u.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(24 * time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-composition-source"})
	if err != nil {
		t.Fatal(err)
	}
	fact := filevault.ReadyFileVersion{WorkspaceID: f.wid, FileID: u.FileID, VersionID: u.VersionID, SHA256: *u.SHA256, ByteSize: *u.ByteSize, Kind: "video"}
	m := media.CompositionManifest{Schema: 1, WorkspaceID: f.wid, Output: media.CompositionSpec{Width: 64, Height: 64, FPS: 10, DurationMS: 2000}, Shots: []media.CompositionShot{{File: fact, DurationMS: 1000, Fit: "contain"}, {File: fact, DurationMS: 1000, Fit: "contain"}}}
	plan, err := media.CompileComposition(m, media.CompositionLimits{MaxDurationMS: 600000, MaxWidth: 4096, MaxHeight: 4096, MaxInputs: 400, MaxCaptionBytes: 3000000})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "composition-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "composition-confirm"); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	root, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	var graph workflow.DAG
	nodeInputDigest := plan.InputDigest()
	if len(logical) > 0 && logical[0] {
		nodeInputDigest = strings.Repeat("c", 64)
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), root.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			var err error
			graph, err = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: nodeInputDigest, SpecDigest: plan.SpecDigest()}}})
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	version, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, WorkVersionInput{GraphID: graph.ID, NodeKey: "compose"})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewCompositionStage(f.transactions, f.creation, objects, CompositionStageConfig{Render: media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "checkpoints"), Image: image, Timeout: 30 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}, Clock: f.now, Plan: func(context.Context, WorkflowStageInput) (media.CompositionPlan, error) { return plan, nil }})
	if err != nil {
		t.Fatal(err)
	}
	return compositionApplicationFixture{admissionFixture: f, objects: objects, plan: plan, version: version, handler: handler, backend: NewWorkflowExecutionBackend(f.transactions, f.creation, f.now), license: license, inputVersion: u.VersionID}
}

func (f compositionApplicationFixture) assertPublished(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		axes, err := media.ReadVersionAxesTx(ctx, mediastore.New(tx), f.wid, f.version.ID)
		if err != nil || axes.Output == nil || axes.Technical.State != "succeeded" || axes.Review.Machine.State != "unknown" || axes.Quality.State != "unreviewed" || axes.Acceptance.State != "unaccepted" {
			t.Fatal("technical publication altered independent axes", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var outputs, files, attempts int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM work_version_outputs),(SELECT count(*) FROM files),(SELECT count(*) FROM ai_attempts)`).Scan(&outputs, &files, &attempts); err != nil || outputs != 1 || files != 2 || attempts != 0 {
		t.Fatal("composition duplicated output or fabricated AI call", outputs, files, attempts, err)
	}
}

func TestCompositionStagePublishesThroughActualWorkerAndRenewsLease(t *testing.T) {
	f := compositionAppFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	worker := &WorkflowWorker{Backend: f.backend, Handlers: []WorkflowStageHandler{f.handler}, Config: WorkflowWorkerConfig{PollInterval: time.Millisecond, LeaseTTL: time.Second, HeartbeatInterval: 150 * time.Millisecond, DatabaseTimeout: 400 * time.Millisecond, JobTimeout: 25 * time.Second, ShutdownTimeout: time.Second}, Observe: func(e WorkflowWorkerEvent) {
		if e.Event == "workflow.job.completed" {
			cancel()
		}
	}}
	start := time.Now()
	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) <= time.Second {
		t.Fatal("test did not cross the original lease window")
	}
	f.assertPublished(t)
	var output string
	if err := f.db.QueryRow(`SELECT file_version_id FROM work_version_outputs WHERE work_version_id=$1`, f.version.ID).Scan(&output); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.CreateLicense(context.Background(), f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: output, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "independent-license-must-not-override"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("derived output accepted independent license", err)
	}
	if err := f.service.assets.RevokeLicense(context.Background(), f.session, f.wid, f.license.ID); err != nil {
		t.Fatal(err)
	}
	err := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		return assets.RequireReferenceLicenses(context.Background(), assetmerchant.New(tx, creationstore.Projects(tx, f.creation)), f.wid, "CN", []assets.StoryboardReference{{Kind: "file", ID: output}}, f.now())
	})
	var blocked *assets.LicenseBlockedError
	if !errors.As(err, &blocked) {
		t.Fatal("source revocation did not restrict derived output", err)
	}
}

func TestCompositionStageRecoversBytesAfterPublicationRollback(t *testing.T) {
	f := compositionAppFixture(t)
	ctx := context.Background()
	job := claimCompose(t, f.admissionFixture)
	input, err := f.backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.handler.Execute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION composition_publication_fault() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_COMPOSITION_PUBLICATION';END$$;CREATE TRIGGER composition_publication_fault BEFORE INSERT ON work_version_outputs FOR EACH ROW EXECUTE FUNCTION composition_publication_fault()`); err != nil {
		t.Fatal(err)
	}
	if err := f.backend.Complete(ctx, job, kernel.NewID(), result); err == nil {
		t.Fatal("publication fault ignored")
	}
	var files, outputs int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM files),(SELECT count(*) FROM work_version_outputs)`).Scan(&files, &outputs); err != nil || files != 1 || outputs != 0 {
		t.Fatal("failed publication left partial file facts", files, outputs, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION composition_publication_fault() CASCADE`); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := f.db.QueryRow(`SELECT storage_key FROM file_replicas WHERE version_id=$1`, f.inputVersion).Scan(&key); err != nil {
		t.Fatal(err)
	}
	path, err := f.objects.Path(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// Source bytes are now absent: only the durable original checkpoint can work.
	input, err = f.backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := f.handler.Execute(ctx, input)
	if err != nil {
		t.Fatal("checkpoint recovery rerendered missing source", err)
	}
	if err := f.backend.Complete(ctx, job, kernel.NewID(), restored); err != nil {
		t.Fatal(err)
	}
	f.assertPublished(t)
}

func TestCompositionStageRejectsRevokedLicenseBeforePublication(t *testing.T) {
	f := compositionAppFixture(t)
	ctx := context.Background()
	job := claimCompose(t, f.admissionFixture)
	input, err := f.backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.handler.Execute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.assets.RevokeLicense(ctx, f.session, f.wid, f.license.ID); err != nil {
		t.Fatal(err)
	}
	err = f.backend.Complete(ctx, job, kernel.NewID(), result)
	var blocked *assets.LicenseBlockedError
	if !errors.As(err, &blocked) {
		t.Fatal("revoked composition source published", err)
	}
	var outputs int
	if err := f.db.QueryRow(`SELECT count(*) FROM work_version_outputs`).Scan(&outputs); err != nil || outputs != 0 {
		t.Fatal("revoked output retained", err)
	}
}

func TestCompositionStageLostOwnerCannotPublishAndNewOwnerAdoptsCheckpoint(t *testing.T) {
	f := compositionAppFixture(t)
	ctx := context.Background()
	leases := workflowstore.NewLeases(f.transactions)
	old, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "compose"}}, 150*time.Millisecond)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	input, err := f.backend.Load(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	late, err := f.handler.Execute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.backend.Complete(ctx, old, kernel.NewID(), late); !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("expired owner published", err)
	}
	next, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "compose"}}, 30*time.Second)
	if err != nil || !found || next.JobID != old.JobID || next.Fence <= old.Fence {
		t.Fatal("original job was not fenced for recovery", err)
	}
	input, err = f.backend.Load(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := f.handler.Execute(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.backend.Complete(ctx, next, kernel.NewID(), recovered); err != nil {
		t.Fatal(err)
	}
	f.assertPublished(t)
}

func TestCompositionStageRequiresExactMaterializationBindingForLogicalNode(t *testing.T) {
	f := compositionAppFixture(t, true)
	ctx := context.Background()
	job, found, e := f.backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{f.handler.Route}, 30*time.Second)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	input, e := f.backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.handler.Execute(ctx, input); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("logical source accepted without a binding", e)
	}
	e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, e := media.BindCompositionPlanTx(ctx, mediastore.New(tx), f.wid, f.version.ID, f.plan)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	result, e := f.handler.Execute(ctx, input)
	if e != nil {
		t.Fatal("exact materialization binding rejected", e)
	}
	if e = f.backend.Complete(ctx, job, kernel.NewID(), result); e != nil {
		t.Fatal(e)
	}
	f.assertPublished(t)
}
