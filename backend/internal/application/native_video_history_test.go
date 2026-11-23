package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// This fixture creates the old 5.5-second edit before confirmation, with a
// six-second native result. It uses owner ports to seed already completed
// external work; it never rewrites a frozen snapshot or authorizes a new POST.
func nativeVideoHistorySourceFixture(t *testing.T) (admissionFixture, M1GenerationConfig, identity.Session, media.WorkVersion, media.AssessmentEvent) {
	t.Helper()
	return marketingRepairFixtureWithHistory(t, nil, m1MeteringFixture{VideoUnit: "second"}, true)
}

// Historical fixtures use the release format that existed before preview bases
// and sample scopes. Current merchant release still requires their live gates.
func releaseHistoricalStoryboardTx(ctx context.Context, tx *sql.Tx, f admissionFixture, doc creation.StoryboardDocument, budget billing.MarketingBudget) error {
	snapshot, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	production, err := workflow.ReleaseStoryboardTx(ctx, workflowstore.New(tx), workflow.StoryboardProduction{
		WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: budget.VideoTaskID,
		BudgetID: budget.ID, Revision: doc.Revision, Digest: doc.Digest, Snapshot: snapshot,
	}, budget.BaseUnitID, f.now(), workflow.StoryboardAction{
		ActorID: f.session.UserID, KeyDigest: m1Digest("historical-production"), RequestDigest: m1Digest(doc),
	})
	if err != nil {
		return err
	}
	return registerTaskExecutionTx(ctx, tx, f.wid, production.JobID, "production")
}

func nativeVideoHistoryProduction(t *testing.T, f admissionFixture, cfg M1GenerationConfig, doc creation.StoryboardDocument, raw []byte, backend WorkflowExecutionBackend, runtime *M1MarketingRuntime) {
	t.Helper()
	ctx := context.Background()
	g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var plan workflow.DAGPlan
	if err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, cfg.TaskID, true)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		plan, e = m1FrozenProductionPlan(doc, budget.Lines)
		if e != nil {
			return e
		}
		return releaseHistoricalStoryboardTx(ctx, tx, f, doc, budget)
	}); err != nil {
		t.Fatal("historical production release", err)
	}
	root, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "storyboard_production"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("historical production root", found, err)
	}
	if err = backend.Complete(ctx, root, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		_, e := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		return e
	}}); err != nil {
		t.Fatal("historical production graph", err)
	}
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("historical video claim", found, err)
	}
	in, err := backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	var scope m1GenerationScope
	if err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) (err error) {
		step := "gates"
		defer func() {
			if err != nil {
				err = fmt.Errorf("%s: %w", step, err)
			}
		}()
		var e error
		scope, e = g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		step = "production content"
		if e = g.productionContent(ctx, tx, &scope); e != nil {
			return e
		}
		step = "line"
		scope.line, e = m1StageLine(scope.budget.Lines, "video.image_to_video")
		if e != nil {
			return e
		}
		step = "compiler rule"
		rule, e := g.runCompilationRule(ctx, tx, job.WorkspaceID, job.RunID)
		if e != nil {
			return e
		}
		// Already external fixture facts have synthetic request provenance, just
		// like the repair execution fixture. They do not pass through today's
		// new-request compiler or claim that a new fractional POST is allowed.
		scope.compilationRule = rule
		scope.compilationDigest = m1Digest([]string{"synthetic-historical-compilation", doc.Digest})
		scope.compiled = &creation.CompiledShot{Source: scope.shot, MotionPrompt: "synthetic historical native six-second video"}
		step = "execution source"
		source, e := catalogreadmodel.New(tx).ReadExecutionSource(ctx, scope.line.CapabilityVersionID, scope.line.TierVersionID, cfg.Budget.Provider, cfg.Budget.AccountRef, cfg.Budget.Region)
		if e != nil {
			return e
		}
		step = "snapshot"
		snapshot, e := catalog.ResolveExecutionSnapshot(source)
		if e != nil {
			return e
		}
		step = "references"
		if e = g.bindGenerationReferences(ctx, tx, &scope, snapshot, false); e != nil {
			return e
		}
		// The historical request was six native seconds. Its exact reference and
		// source proofs are built once and remain immutable after preparation.
		constraints := ai.RequestConstraints{Version: 1, VerificationID: snapshot.VerificationID, SourceDigest: snapshot.Digest, Model: snapshot.Selection.Model, Mode: "first_frame_video", Duration: 6, Resolution: "720P", PromptDigest: ai.RequestPromptDigest(scope.compiled.MotionPrompt), ReferenceDigest: scope.attempt.Metadata.ReferenceDigest}
		metadata := scope.attempt.Metadata
		metadata.InputDigest = m1Digest([]string{"historical-native-video", doc.Digest, job.JobID})
		metadata.CompilationRule = rule
		metadata.CompilationDigest = scope.compilationDigest
		metadata.ExecutionVerificationID = snapshot.VerificationID
		metadata.ExecutionSourceDigest = snapshot.Digest
		metadata.ExecutionConstraintsDigest = ai.RequestConstraintsDigest(constraints)
		store := aistore.New(tx)
		step = "prepare attempt"
		scope.attempt, e = ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: f.wid, RunID: job.RunID, JobID: job.JobID, UnitID: scope.budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(snapshot.Selection), Metadata: metadata}, f.now())
		if e != nil {
			return e
		}
		step = "queue"
		if e = g.prepareControl(ctx, tx, &scope, true); e != nil {
			return e
		}
		step = "submit"
		decision, e := g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: scope.attempt.ID, Kind: "submit", Micros: 3600000})
		if e != nil {
			return e
		}
		if decision.Action != "submit" {
			return kernel.ErrConflict
		}
		step = "observe success"
		return nativeVideoHistorySuccess(ctx, store, scope.attempt, "historical-source-video", ai.NativeUsage{VideoCount: 1, VideoSeconds: 6, ResolutionTier: 720})
	}); err != nil {
		t.Fatal("historical source attempt", err)
	}
	id := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, err := filevault.ValidateGenerated(ctx, cfg.Objects, cfg.Validator, id, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	record, err := file.Record()
	if err != nil {
		t.Fatal(err)
	}
	out := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: f.wid, ProjectID: f.project, TaskID: cfg.TaskID, RequestID: job.RequestID, RunID: job.RunID, JobID: job.JobID, AttemptID: scope.attempt.ID, CreatorID: f.session.UserID, Kind: "video", ItemKey: doc.Content.Shots[0].ID, InputDigest: scope.attempt.Metadata.InputDigest, Digest: record.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: record.ByteSize, ContentType: record.Media.ContentType, Width: record.Media.Width, Height: record.Media.Height, DurationMS: int64(record.Media.DurationSeconds*1000 + 0.5), CreatedAt: f.now()}
	if err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, e := creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), out)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if err = backend.Complete(ctx, job, kernel.NewID(), g.mediaPublication(scope, out, file)); err != nil {
		t.Fatal("historical video publication", err)
	}
	if err = runtime.Reconcile(ctx); err != nil {
		t.Fatal("historical video settlement", err)
	}
}

func nativeVideoHistorySuccess(ctx context.Context, store *aistore.Store, attempt ai.Attempt, external string, usage ai.NativeUsage) error {
	at, err := store.ControlNow(ctx)
	if err != nil {
		return err
	}
	if _, err = ai.RecordExternalIdentityTx(ctx, store, attempt.WorkspaceID, attempt.ID, external, at); err != nil {
		return err
	}
	for _, state := range []string{"accepted", "succeeded"} {
		at, err = store.ControlNow(ctx)
		if err != nil {
			return err
		}
		if err = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: attempt.WorkspaceID, AttemptID: attempt.ID, State: state, ExternalID: external, RequestID: external, ObservedAt: at}); err != nil {
			return err
		}
	}
	_, err = ai.RecordNativeUsageTx(ctx, store, ai.UsageObservation{WorkspaceID: attempt.WorkspaceID, AttemptID: attempt.ID, Capability: attempt.Selection.CapabilityCode, NativeUsage: usage, ObservedAt: at})
	return err
}

func TestM1HistoricalFractionalRepairVideoSettlesOriginalQuantity(t *testing.T) {
	f, cfg, admin, version, event := nativeVideoHistorySourceFixture(t)
	f, policy, controls, authority, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, "historical-fractional-repair", true, false)
	authority.ProfileDigest = m1ExecutionProfile(f.wid, authority.TaskID, cfg.Models)
	ctx := context.Background()
	attempt := attempts[0]
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, store, policy, authority, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		if _, e := ai.QueueExecutionTx(ctx, store, controls, policy, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: authority.ID}); e != nil {
			return e
		}
		d, e := ai.StepRepairExecutionTx(ctx, store, controls, policy, authority.ID, authority.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: authority.Stages[0].MaxMicros})
		if e != nil {
			return e
		}
		if d.Action != "submit" {
			return kernel.ErrConflict
		}
		return nativeVideoHistorySuccess(ctx, store, attempt, "historical-repair-frame", ai.NativeUsage{ImageCount: 1})
	}); err != nil {
		t.Fatal("historical repair frame attempt", err)
	}
	cfg.TaskID, cfg.RepairID, cfg.Budget = authority.TaskID, authority.ID, policy
	g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, authority.TaskID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "keyframe"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("historical repair frame claim", found, err)
	}
	in, err := backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := m1FrozenDocument(in.Command.Storyboard)
	if err != nil || doc.Content.DurationMs != "5500" || doc.Content.Shots[0].EndMs != "5500" {
		t.Fatal("fractional source was lost", err)
	}
	var original filevault.GeneratedRecord
	if err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var found bool
		var e error
		original, found, e = filevaultstore.NewGeneratedStore(tx).FindGenerated(ctx, f.wid, *doc.Content.Shots[0].KeyframeVersionID)
		if e == nil && !found {
			return kernel.ErrNotFound
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := filevault.ReadVerified(cfg.Objects, original.VersionID, original.SHA256, original.ByteSize)
	if err != nil {
		t.Fatal(err)
	}
	id := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, err := filevault.ValidateGeneratedImage(ctx, cfg.Objects, cfg.Validator, id, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	record, err := file.Record()
	if err != nil {
		t.Fatal(err)
	}
	out := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: f.wid, ProjectID: f.project, TaskID: authority.TaskID, RequestID: authority.RequestID, RunID: authority.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID, Kind: "keyframe", ItemKey: doc.Content.Shots[0].ID, InputDigest: attempt.Metadata.InputDigest, Digest: record.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: record.ByteSize, ContentType: record.Media.ContentType, Width: record.Media.Width, Height: record.Media.Height, CreatedAt: f.now()}
	if err = backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "succeeded", AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error { return g.lockRepairPublicationSource(ctx, tx, in) }, Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		if _, e := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file); e != nil {
			return e
		}
		creates := creationstore.New(tx, creationstore.References{})
		if _, e := creation.StageOutputTx(ctx, creates, out); e != nil {
			return e
		}
		if e := creation.PublishStageOutputTx(ctx, creates, out, result.ID); e != nil {
			return e
		}
		if e := assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, f.creation)), f.wid, out.FileVersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: *doc.Content.Shots[0].KeyframeVersionID}, f.now()); e != nil {
			return e
		}
		_, e := creation.MaterializeRepairFrameTx(ctx, creates, f.wid, authority.ID, func(ctx context.Context) (creation.StoryboardDocument, creation.StageOutput, error) {
			_, e := g.taskPolicy(ctx, tx)
			return doc, out, e
		})
		return e
	}}); err != nil {
		t.Fatal("historical repair frame publication", err)
	}
	if err = g.accounting().Reconcile(ctx); err != nil {
		t.Fatal("historical repair frame settlement", err)
	}
	verifyRepairVideoAccounting(t, f, g, authority, out)
	var edit, quantity string
	var nativeSeconds int64
	if err = f.db.QueryRow(`SELECT p.snapshot->'content'->>'durationMs', u.video_seconds, a.document->'Fact'->>'Quantity' FROM workflow_storyboard_releases p JOIN creation_stage_outputs o ON o.workspace_id=p.workspace_id AND o.task_id=p.video_task_id AND o.kind='video' JOIN ai_native_usage u ON u.workspace_id=o.workspace_id AND u.attempt_id=o.attempt_id JOIN billing_settlement_actions a ON a.workspace_id=o.workspace_id AND a.document->'Fact'->>'OutputID'=o.id::text WHERE p.workspace_id=$1 AND p.video_task_id=$2`, f.wid, version.TaskID).Scan(&edit, &nativeSeconds, &quantity); err != nil || edit != "5500" || nativeSeconds != 6 || quantity != "6" {
		t.Fatal("historical source facts changed", edit, nativeSeconds, quantity, err)
	}
}
