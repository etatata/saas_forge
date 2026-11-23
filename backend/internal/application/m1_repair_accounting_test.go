package application

import (
	"bytes"
	"context"
	"database/sql"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/workflow"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
)

// Direct SQL probes exercise the funding guard before the registered consumer
// is trusted. Every probe rolls back; no forged receipt becomes an audit fact.
func probeRepairAccountingSQL(t *testing.T, f admissionFixture, a ai.RepairExecutionAuthority, output creation.StageOutput) {
	t.Helper()
	ctx := context.Background()
	e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var auth, logical, scope, line, original, sourceOutput, peerAuth string
		if e := tx.QueryRowContext(ctx, `SELECT id::text,logical_unit_id::text,repair_scope_id::text,line_key,original_action_id::text,source_output_id::text FROM billing_platform_repair_stages WHERE workspace_id=$1 AND request_id=$2 AND capability_code='image.generate'`, f.wid, a.ID).Scan(&auth, &logical, &scope, &line, &original, &sourceOutput); e != nil {
			return e
		}
		if e := tx.QueryRowContext(ctx, `SELECT id::text FROM billing_platform_repair_stages WHERE workspace_id=$1 AND request_id<>$2 AND capability_code='image.generate'`, f.wid, a.ID).Scan(&peerAuth); e != nil {
			return e
		}
		proof, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, f.wid, output.JobID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		old, found, e := billingstore.New(tx).ReadSettlementAction(ctx, f.wid, original)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		base := billing.SettlementReceipt{ActionID: proof, UnitID: a.UnitID, ReservationID: old.ReservationID, LineKey: line, CreatedAt: f.now(), MeteredQuantity: "0", Fact: billing.SettlementFact{Kind: "complete", Reason: "quality_repair", LogicalUnitID: logical, RepairScopeID: scope, AuthorizationID: auth, OriginalActionID: original, OutputID: output.ID, OutputDigest: output.Digest, Quantity: "1", ProofID: proof, PolicyVersion: billing.M1SettlementPolicy}}
		assertRepairSQLWaitsForControl(t, f, output.AttemptID, base)
		for _, probe := range []struct {
			name   string
			change func(*billing.SettlementReceipt)
		}{
			{"initial", func(r *billing.SettlementReceipt) { r.Fact.Reason = "initial" }},
			{"new_logical_unit", func(r *billing.SettlementReceipt) { r.Fact.LogicalUnitID = kernel.NewID() }},
			{"wrong_scope", func(r *billing.SettlementReceipt) { r.Fact.RepairScopeID = kernel.NewID() }},
			{"peer_authority", func(r *billing.SettlementReceipt) { r.Fact.AuthorizationID = peerAuth }},
			{"missing_authority", func(r *billing.SettlementReceipt) { r.Fact.AuthorizationID = "" }},
			{"wrong_quantity", func(r *billing.SettlementReceipt) { r.Fact.Quantity = "2" }},
			{"wrong_digest", func(r *billing.SettlementReceipt) { r.Fact.OutputDigest = strings.Repeat("e", 64) }},
			{"metered_again", func(r *billing.SettlementReceipt) { r.MeteredQuantity = "1" }},
			{"waived_again", func(r *billing.SettlementReceipt) { r.WaivedCredits = 1 }},
			{"changed_output_and_authority", func(r *billing.SettlementReceipt) { r.Fact.OutputID = sourceOutput; r.Fact.AuthorizationID = "" }},
		} {
			r := base
			probe.change(&r)
			if _, e = tx.ExecContext(ctx, `SAVEPOINT repair_accounting_probe`); e != nil {
				return e
			}
			invalid := billingstore.New(tx).InsertSettlementAction(ctx, f.wid, r)
			if _, e = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT repair_accounting_probe`); e != nil {
				return e
			}
			if invalid == nil || !strings.Contains(invalid.Error(), "BILLING_REPAIR_COMPLETION_SOURCE_INVALID") {
				t.Errorf("SQL accepted forged repair receipt %s: %v", probe.name, invalid)
			}
		}
		if _, e = tx.ExecContext(ctx, `SAVEPOINT repair_missing_settlement`); e != nil {
			return e
		}
		invalid := creationstore.New(tx, creationstore.References{}).ConsumeStageOutput(ctx, output, proof)
		if _, e = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT repair_missing_settlement`); e != nil {
			return e
		}
		if invalid == nil || !strings.Contains(invalid.Error(), "CREATION_REPAIR_SETTLEMENT_REQUIRED") {
			t.Errorf("repair consumption accepted without zero-delta settlement: %v", invalid)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}

func faultRepairAccountingConsumption(t *testing.T, f admissionFixture, g *m1Generator, out creation.StageOutput) {
	t.Helper()
	ctx := context.Background()
	if _, e := f.db.Exec(`CREATE FUNCTION test_repair_consumption_fault() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_REPAIR_CONSUMPTION_FAULT'; END $$; CREATE TRIGGER test_repair_consumption_fault BEFORE INSERT ON creation_stage_consumptions FOR EACH ROW EXECUTE FUNCTION test_repair_consumption_fault()`); e != nil {
		t.Fatal(e)
	}
	e := g.accounting().Reconcile(ctx)
	if _, cleanup := f.db.Exec(`DROP TRIGGER test_repair_consumption_fault ON creation_stage_consumptions; DROP FUNCTION test_repair_consumption_fault()`); cleanup != nil {
		t.Fatal(cleanup)
	}
	if e == nil || !strings.Contains(e.Error(), "SYNTHETIC_REPAIR_CONSUMPTION_FAULT") {
		t.Errorf("expected post-settlement consumption fault, got %v", e)
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		proof, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, f.wid, out.JobID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		if _, found, e = billingstore.New(tx).ReadSettlementAction(ctx, f.wid, proof); e != nil {
			return e
		}
		if found {
			return errors.New("failed repair consumption retained settlement receipt")
		}
		consumed, e := creationstore.New(tx, creationstore.References{}).StageConsumed(ctx, f.wid, out.ID)
		if e != nil {
			return e
		}
		if consumed {
			return errors.New("failed repair consumption retained stage receipt")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestRepairMaterializedVideoRequiresExactNewFirstFrame(t *testing.T) {
	m := creation.RepairFrameMaterialization{FrameOutputID: "a1111111-1111-4111-8111-111111111111", FrameVersionID: "a2222222-2222-4222-8222-222222222222", FrameSHA256: strings.Repeat("a", 64)}
	output := creation.StageOutput{Kind: "video"}
	matching := ai.ReferenceBinding{Position: 0, Kind: "file", EntityID: "a3333333-3333-4333-8333-333333333333", VersionID: m.FrameVersionID, FileVersionID: m.FrameVersionID, MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN", Digest: strings.Repeat("a", 64)}
	for _, c := range []struct {
		name    string
		change  func(*ai.ReferenceBinding)
		missing bool
		want    bool
	}{
		{name: "exact new frame", want: true},
		{name: "old frame", change: func(b *ai.ReferenceBinding) {
			b.VersionID = "a4444444-4444-4444-8444-444444444444"
			b.FileVersionID = b.VersionID
		}},
		{name: "wrong bytes", change: func(b *ai.ReferenceBinding) { b.Digest = strings.Repeat("b", 64) }},
		{name: "different reference role", change: func(b *ai.ReferenceBinding) { b.Role = "last_frame" }},
		{name: "wrong entity", change: func(b *ai.ReferenceBinding) { b.EntityID = "a5555555-5555-4555-8555-555555555555" }},
		{name: "missing proof", missing: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			binding := matching
			if c.change != nil {
				c.change(&binding)
			}
			p := ai.ReferencePolicy{Rule: ai.ReferenceBindingV1, ScopeDigest: strings.Repeat("c", 64), Bindings: []ai.ReferenceBinding{binding}}
			raw, e := json.Marshal(p.Bindings)
			if e != nil {
				t.Fatal(e)
			}
			metadata := ai.AttemptMetadata{ReferenceRule: p.Rule, ReferenceScopeDigest: p.ScopeDigest, ReferenceDigest: ai.ReferencePolicyDigest(p), ReferenceBindings: string(raw)}
			if c.missing {
				metadata = ai.AttemptMetadata{}
			}
			e = repairMaterializedOutput(m, "a3333333-3333-4333-8333-333333333333", output, metadata)
			if (e == nil) != c.want {
				t.Errorf("exact frame binding accepted=%v want %v: %v", e == nil, c.want, e)
			}
		})
	}
}

func TestRepairSettlementRequiresZeroAmountsQuantityAndLedgerReferences(t *testing.T) {
	for _, c := range []struct {
		name string
		r    billing.SettlementReceipt
		want bool
	}{
		{name: "zero delta", r: billing.SettlementReceipt{MeteredQuantity: "0"}, want: true},
		{name: "charged", r: billing.SettlementReceipt{MeteredQuantity: "0", Charged: 1}},
		{name: "released", r: billing.SettlementReceipt{MeteredQuantity: "0", Released: 1}},
		{name: "returned", r: billing.SettlementReceipt{MeteredQuantity: "0", Returned: 1}},
		{name: "waived", r: billing.SettlementReceipt{MeteredQuantity: "0", WaivedCredits: 1}},
		{name: "new quantity", r: billing.SettlementReceipt{MeteredQuantity: "1"}},
		{name: "missing quantity", r: billing.SettlementReceipt{}},
		{name: "charge ledger", r: billing.SettlementReceipt{MeteredQuantity: "0", ChargeLedgerID: "a1111111-1111-4111-8111-111111111111"}},
		{name: "release ledger", r: billing.SettlementReceipt{MeteredQuantity: "0", ReleaseLedgerID: "a1111111-1111-4111-8111-111111111111"}},
		{name: "return ledger", r: billing.SettlementReceipt{MeteredQuantity: "0", ReturnLedgerID: "a1111111-1111-4111-8111-111111111111"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := zeroRepairSettlement(c.r); got != c.want {
				t.Fatalf("receipt accepted=%v want %v", got, c.want)
			}
		})
	}
}

// All licensing gates must run after the last control lock wait, not merely
// after the wallet wait. Expiration cannot be frozen at the earlier check.
func expireRepairLicenseDuringControlWait(t *testing.T, f admissionFixture, g *m1Generator, out creation.StageOutput) {
	t.Helper()
	ctx := context.Background()
	originalClock := g.cfg.Clock
	var clock atomic.Int64
	clock.Store(f.now().UnixNano())
	g.cfg.Clock = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	defer func() { g.cfg.Clock = originalClock }()
	locker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer locker.Rollback()
	var pid int
	if e = locker.QueryRow(`SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	if _, e = locker.Exec(`SELECT id FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, f.wid, out.AttemptID); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	go func() { done <- g.accounting().Reconcile(waitCtx) }()
	blocked := false
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		if e = f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !blocked {
		_ = locker.Rollback()
		<-done
		t.Fatal("repair accounting did not reach control lock wait")
	}
	clock.Store(f.now().Add(2 * time.Hour).UnixNano())
	_ = locker.Rollback()
	e = <-done
	var license *assets.LicenseBlockedError
	if !errors.As(e, &license) {
		t.Fatalf("license expired during control wait was accepted: %v", e)
	}
}

// The consumer sees real newly decoded MP4 files and the exact materialized
// frame. Native success/usage are synthetic; this does not exercise provider I/O.
func verifyRepairVideoAccounting(t *testing.T, f admissionFixture, g *m1Generator, a ai.RepairExecutionAuthority, frame creation.StageOutput) {
	t.Helper()
	ctx := context.Background()
	if e := g.reconcileGraphs(ctx); e != nil {
		t.Fatal(e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, a.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
	if e != nil || !found {
		t.Fatal("repair video claim", found, e)
	}
	input, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	var attempt ai.Attempt
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		materialized, found, e := creationstore.New(tx, creationstore.References{}).FindRepairMaterialization(ctx, f.wid, a.ID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		p := ai.ReferencePolicy{Rule: ai.ReferenceBindingV1, ScopeDigest: m1Digest([]string{"synthetic-repair-video", materialized.Digest}), Bindings: []ai.ReferenceBinding{{Position: 0, Kind: "file", EntityID: frame.FileID, VersionID: frame.FileVersionID, FileVersionID: frame.FileVersionID, MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN", Digest: frame.Digest}}}
		bindings, e := json.Marshal(p.Bindings)
		if e != nil {
			return e
		}
		stage := a.Stages[1]
		metadata := ai.AttemptMetadata{InputDigest: m1Digest([]string{a.ID, job.JobID}), CompilationRule: a.CompilerRule, CompilationDigest: m1Digest([]string{a.SourceDigest, materialized.Digest}), ExecutionVerificationID: stage.VerificationID, ExecutionSourceDigest: stage.ConstraintSourceDigest, ExecutionConstraintsDigest: m1Digest([]string{"synthetic-exact-video-request", materialized.Digest, ai.ReferencePolicyDigest(p)}), ReferenceRule: p.Rule, ReferenceScopeDigest: p.ScopeDigest, ReferenceDigest: ai.ReferencePolicyDigest(p), ReferenceBindings: string(bindings)}
		store := aistore.New(tx)
		attempt, e = ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: f.wid, RunID: a.RunID, JobID: job.JobID, UnitID: a.UnitID, Number: 1, Selection: stage.Selection, Metadata: metadata}, f.now())
		if e != nil {
			return e
		}
		if _, e = ai.QueueExecutionTx(ctx, store, *g.cfg.Controls, g.cfg.Budget, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID, QuerySupported: true}); e != nil {
			return e
		}
		if _, e = g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: stage.MaxMicros}); e != nil {
			return e
		}
		at, e := store.ControlNow(ctx)
		if e != nil {
			return e
		}
		external := "synthetic-repair-accounting-video"
		if _, e = ai.RecordExternalIdentityTx(ctx, store, f.wid, attempt.ID, external, at); e != nil {
			return e
		}
		for _, state := range []string{"accepted", "succeeded"} {
			at, e = store.ControlNow(ctx)
			if e != nil {
				return e
			}
			if e = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: state, ExternalID: external, RequestID: external, ObservedAt: at}); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	financial := marketingRepairFinancialSnapshot(t, f)
	action := kernel.NewID()
	for _, c := range []struct {
		name                string
		seconds, resolution int
		valid               bool
		reportedMS          int64
		nativeSeconds       int64
	}{{"short decoded video", 1, 720, false, 0, 6}, {"inflated cached duration", 1, 720, false, 6000, 6}, {"wrong native resolution", 6, 1080, false, 0, 6}, {"native duration differs from original", 6, 720, false, 0, 7}, {"exact decoded video", 6, 720, true, 0, 6}} {
		raw, e := exec.Command("docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", g.cfg.Composition.Image, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=red:s=64x64:r=30", "-t", strconv.Itoa(c.seconds), "-an", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
		if e != nil {
			t.Fatal(e)
		}
		id := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
		file, e := filevault.ValidateGenerated(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		record, e := file.Record()
		if e != nil {
			t.Fatal(e)
		}
		out := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: f.wid, ProjectID: frame.ProjectID, TaskID: a.TaskID, RequestID: a.RequestID, RunID: a.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID, Kind: "video", ItemKey: frame.ItemKey, InputDigest: attempt.Metadata.InputDigest, Digest: record.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: record.ByteSize, ContentType: record.Media.ContentType, Width: record.Media.Width, Height: record.Media.Height, DurationMS: int64(record.Media.DurationSeconds*1000 + 0.5), CreatedAt: f.now()}
		if c.reportedMS > 0 {
			out.DurationMS = c.reportedMS
		}
		var policy m1TaskPolicy
		fault := errors.New("synthetic invalid repair video rollback")
		result := WorkflowStageResult{Status: "succeeded", AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error {
			if e := g.lockRepairPublicationSource(ctx, tx, input); e != nil {
				return e
			}
			var e error
			policy, e = g.taskPolicy(ctx, tx)
			return e
		}, Publish: func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
			if _, e := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file); e != nil {
				return e
			}
			if _, e := creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), out); e != nil {
				return e
			}
			if e := assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), f.wid, out.FileVersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: frame.FileVersionID}, g.cfg.Clock()); e != nil {
				return e
			}
			if e := creation.PublishStageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), out, r.ID); e != nil {
				return e
			}
			if _, e := ai.RecordNativeUsageTx(ctx, aistore.New(tx), ai.UsageObservation{WorkspaceID: f.wid, AttemptID: attempt.ID, Capability: "video.image_to_video", NativeUsage: ai.NativeUsage{VideoCount: 1, VideoSeconds: c.nativeSeconds, ResolutionTier: int64(c.resolution)}, ObservedAt: f.now()}); e != nil {
				return e
			}
			if c.valid {
				return nil
			}
			origin, found, e := creationstore.New(tx, creationstore.References{}).FindRepairTaskOrigin(ctx, f.wid, a.ID)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, origin.SourceTaskID, false)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			line, e := m1StageLine(budget.Lines, "video.image_to_video")
			if e != nil {
				return e
			}
			if _, e = g.repairSettlementFact(ctx, tx, policy, out, budget, line, "6", r.ID); e == nil {
				t.Errorf("Go accepted %s as original six-second 720 completion", c.name)
			}
			auth, found, e := billingstore.New(tx).ReadPlatformRepairStage(ctx, f.wid, a.ID, "video.image_to_video")
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			original, found, e := billingstore.New(tx).ReadSettlementAction(ctx, f.wid, auth.OriginalActionID)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			receipt := billing.SettlementReceipt{ActionID: r.ID, UnitID: a.UnitID, ReservationID: original.ReservationID, LineKey: auth.LineKey, CreatedAt: f.now(), MeteredQuantity: "0", Fact: billing.SettlementFact{Kind: "complete", Reason: "quality_repair", LogicalUnitID: auth.LogicalUnitID, RepairScopeID: auth.RepairScopeID, AuthorizationID: auth.ID, OriginalActionID: auth.OriginalActionID, OutputID: out.ID, OutputDigest: out.Digest, Quantity: "6", ProofID: r.ID, PolicyVersion: billing.M1SettlementPolicy}}
			if _, e = tx.ExecContext(ctx, `SAVEPOINT bad_repair_video_receipt`); e != nil {
				return e
			}
			invalid := billingstore.New(tx).InsertSettlementAction(ctx, f.wid, receipt)
			if _, e = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT bad_repair_video_receipt`); e != nil {
				return e
			}
			if invalid == nil || !strings.Contains(invalid.Error(), "BILLING_REPAIR_COMPLETION_SOURCE_INVALID") {
				t.Errorf("SQL accepted %s: %v", c.name, invalid)
			}
			return fault
		}}
		e = backend.Complete(ctx, job, action, result)
		if c.valid {
			if e != nil {
				t.Fatal("valid video publication", e)
			}
		} else if !errors.Is(e, fault) {
			t.Fatal("invalid video probe failed before target", c.name, e)
		}
	}
	if e = g.accounting().Reconcile(ctx); e != nil {
		t.Fatal("covered video settlement", e)
	}
	if e = g.accounting().Reconcile(ctx); e != nil {
		t.Fatal("covered video replay", e)
	}
	if !reflect.DeepEqual(financial, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("video replacement changed original financial facts")
	}
	var quantity, logical, expectedLogical string
	var complete int
	if e = f.db.QueryRow(`SELECT count(*),max(a.document->'Fact'->>'Quantity'),max(a.document->'Fact'->>'LogicalUnitID'),max(s.logical_unit_id::text) FROM billing_settlement_actions a JOIN billing_platform_repair_stages s ON s.workspace_id=a.workspace_id AND s.id::text=a.document->'Fact'->>'AuthorizationID' WHERE s.request_id=$1 AND s.capability_code='video.image_to_video' AND a.kind='complete'`, a.ID).Scan(&complete, &quantity, &logical, &expectedLogical); e != nil || complete != 1 || quantity != "6" || logical != expectedLogical {
		t.Fatal("video repair did not preserve original quantity", complete, quantity, logical, expectedLogical, e)
	}
}

// The SQL backstop must serialize against the same attempt writer as native
// control. This probe verifies the wait itself, without inventing transitions
// from an already on-time terminal native success.
func assertRepairSQLWaitsForControl(t *testing.T, f admissionFixture, attempt string, receipt billing.SettlementReceipt) {
	t.Helper()
	ctx := context.Background()
	locker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer locker.Rollback()
	var pid int
	if e = locker.QueryRow(`SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	if _, e = locker.Exec(`SELECT id FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, f.wid, attempt); e != nil {
		t.Fatal(e)
	}
	rollback := errors.New("synthetic SQL serialization probe rollback")
	done := make(chan error, 1)
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	go func() {
		done <- f.transactions.WithinTx(queryCtx, func(tx *sql.Tx) error {
			if e := billingstore.New(tx).InsertSettlementAction(queryCtx, f.wid, receipt); e != nil {
				return e
			}
			return rollback
		})
	}()
	blocked := false
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		if e = f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = locker.Rollback()
	e = <-done
	if !blocked {
		t.Error("repair settlement SQL did not wait for control attempt")
	}
	if !errors.Is(e, rollback) {
		t.Fatalf("SQL serialization probe failed before source guard: %v", e)
	}
}

// Publication alone cannot settle a repair frame before its immutable binding.
func rejectRepairSettlementBeforeMaterialization(t *testing.T, ctx context.Context, tx *sql.Tx, g *m1Generator, out creation.StageOutput, proof string) error {
	t.Helper()
	policy, e := g.taskPolicy(ctx, tx)
	if e != nil {
		return e
	}
	stage, found, e := billingstore.New(tx).ReadPlatformRepairStage(ctx, out.WorkspaceID, g.cfg.RepairID, "image.generate")
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrNotFound
	}
	budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, out.WorkspaceID, stage.SourceTaskID, false)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrNotFound
	}
	line, e := m1StageLine(budget.Lines, "image.generate")
	if e != nil {
		return e
	}
	if _, e = g.repairSettlementFact(ctx, tx, policy, out, budget, line, "1", proof); !errors.Is(e, kernel.ErrConflict) {
		t.Errorf("repair completion without materialization returned %v", e)
	}
	original, found, e := billingstore.New(tx).ReadSettlementAction(ctx, out.WorkspaceID, stage.OriginalActionID)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrNotFound
	}
	receipt := billing.SettlementReceipt{ActionID: proof, UnitID: stage.UnitID, ReservationID: original.ReservationID, LineKey: stage.LineKey, CreatedAt: g.cfg.Clock(), MeteredQuantity: "0", Fact: billing.SettlementFact{Kind: "complete", Reason: "quality_repair", LogicalUnitID: stage.LogicalUnitID, RepairScopeID: stage.RepairScopeID, AuthorizationID: stage.ID, OriginalActionID: stage.OriginalActionID, OutputID: out.ID, OutputDigest: out.Digest, Quantity: stage.Quantity, ProofID: proof, PolicyVersion: billing.M1SettlementPolicy}}
	if _, e = tx.ExecContext(ctx, `SAVEPOINT repair_missing_materialization`); e != nil {
		return e
	}
	invalid := billingstore.New(tx).InsertSettlementAction(ctx, out.WorkspaceID, receipt)
	if _, e = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT repair_missing_materialization`); e != nil {
		return e
	}
	if invalid == nil || !strings.Contains(invalid.Error(), "BILLING_REPAIR_COMPLETION_SOURCE_INVALID") {
		t.Errorf("SQL accepted repair completion before materialization: %v", invalid)
	}
	return nil
}

// Verifier-contract probe: supply an additional authorized request attachment
// that is absent from project/storyboard references. This does not claim the
// current M1 model accepts that attachment as a generation input.
func expireOnlyRepairRequestReference(t *testing.T, f admissionFixture, g *m1Generator, out creation.StageOutput) {
	t.Helper()
	ctx := context.Background()
	raw, e := filevault.ReadVerified(g.cfg.Objects, out.FileVersionID, out.Digest, out.ByteSize)
	if e != nil {
		t.Fatal(e)
	}
	id := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, e := filevault.ValidateGeneratedImage(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, e := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: id.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(30 * time.Second).Format(time.RFC3339), EvidenceRef: "synthetic-request-only-expiry"}); e != nil {
		t.Fatal(e)
	}
	originalClock := g.cfg.Clock
	var clock atomic.Int64
	clock.Store(f.now().UnixNano())
	g.cfg.Clock = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	defer func() { g.cfg.Clock = originalClock }()
	locker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer locker.Rollback()
	var pid int
	if e = locker.QueryRow(`SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	if _, e = locker.Exec(`SELECT id FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, f.wid, out.AttemptID); e != nil {
		t.Fatal(e)
	}
	accepted := errors.New("request-only expired reference was accepted")
	done := make(chan error, 1)
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	go func() {
		done <- g.within(queryCtx, func(ctx context.Context, tx *sql.Tx) error {
			policy, e := g.taskPolicy(ctx, tx)
			if e != nil {
				return e
			}
			policy.request.Attachments = append(append([]creation.InputAttachment{}, policy.request.Attachments...), creation.InputAttachment{ID: kernel.NewID(), Name: "synthetic-extra-reference.png", FileVersionID: &id.VersionID})
			stage, found, e := billingstore.New(tx).ReadPlatformRepairStage(ctx, f.wid, g.cfg.RepairID, "image.generate")
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, stage.SourceTaskID, false)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			line, e := m1StageLine(budget.Lines, "image.generate")
			if e != nil {
				return e
			}
			proof, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, f.wid, out.JobID)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			if _, e = g.repairSettlementFact(ctx, tx, policy, out, budget, line, "1", proof); e != nil {
				return e
			}
			quote, e := billingstore.New(tx).GenerationQuoteID(ctx, f.wid, budget.BaseUnitID)
			if e != nil {
				return e
			}
			_, e = billing.New(nil, g.cfg.Clock).ApplySettlementTx(ctx, billingstore.New(tx), f.wid, quote, line.Key, proof, proof, func(ctx context.Context, wid, unit, key, source string) (billing.SettlementFact, error) {
				if e := g.requireControlCharge(ctx, tx, out); e != nil {
					return billing.SettlementFact{}, e
				}
				fact, e := g.repairSettlementFact(ctx, tx, policy, out, budget, line, "1", proof)
				if e == nil {
					return billing.SettlementFact{}, accepted
				}
				return fact, e
			})
			return e
		})
	}()
	blocked := false
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		if e = f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !blocked {
		_ = locker.Rollback()
		e = <-done
		t.Fatalf("request-only probe did not reach control wait: %v", e)
	}
	clock.Store(f.now().Add(31 * time.Second).UnixNano())
	_ = locker.Rollback()
	e = <-done
	var license *assets.LicenseBlockedError
	if !errors.As(e, &license) {
		t.Fatalf("request-only expiry after control wait: %v", e)
	}
}
