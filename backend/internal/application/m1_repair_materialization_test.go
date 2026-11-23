package application

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// Synthetic native observations exercise durable provenance, not the unwired
// repair generation handler or real-provider acceptance. Media decoding is real.
func TestRepairFrameMaterializationCommitsWithFencedPublication(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t)
	f, p, controls, authority, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, "repair-frame-materialization", true, false)
	authority.ProfileDigest = m1ExecutionProfile(f.wid, authority.TaskID, cfg.Models)
	ctx := context.Background()
	attempt := attempts[0]
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, store, p, authority, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		if _, e := ai.QueueExecutionTx(ctx, store, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: authority.ID}); e != nil {
			return e
		}
		d, e := ai.StepRepairExecutionTx(ctx, store, controls, p, authority.ID, authority.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: authority.Stages[0].MaxMicros})
		if e != nil {
			return e
		}
		if d.Action != "submit" {
			return kernel.ErrConflict
		}
		at, e := workflowstore.New(tx).DBNow(ctx)
		if e != nil {
			return e
		}
		if _, e = ai.RecordExternalIdentityTx(ctx, store, f.wid, attempt.ID, "synthetic-repair-frame", at); e != nil {
			return e
		}
		for _, state := range []string{"accepted", "succeeded"} {
			at, e = workflowstore.New(tx).DBNow(ctx)
			if e != nil {
				return e
			}
			if e = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: state, ExternalID: "synthetic-repair-frame", RequestID: "synthetic-repair-frame", ObservedAt: at}); e != nil {
				return e
			}
		}
		if _, e = ai.RecordNativeUsageTx(ctx, store, ai.UsageObservation{WorkspaceID: f.wid, AttemptID: attempt.ID, Capability: "image.generate", NativeUsage: ai.NativeUsage{ImageCount: 1}, ObservedAt: at}); e != nil {
			return e
		}
		d, e = ai.StepRepairExecutionTx(ctx, store, controls, p, authority.ID, authority.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "advance"})
		if e == nil && !d.AllowPublish {
			return kernel.ErrConflict
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	img := image.NewRGBA(image.Rect(0, 0, 928, 1664))
	for n := 0; n < len(img.Pix); n += 4 {
		copy(img.Pix[n:n+4], []byte{220, 30, 30, 255})
	}
	img.Set(0, 0, color.RGBA{20, 10, 40, 255})
	var raw bytes.Buffer
	if e := png.Encode(&raw, img); e != nil {
		t.Fatal(e)
	}
	identity := filevault.GeneratedIdentity{WorkspaceID: f.wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, e := filevault.ValidateGeneratedImage(ctx, cfg.Objects, cfg.Validator, identity, bytes.NewReader(raw.Bytes()))
	if e != nil {
		t.Fatal(e)
	}
	record, e := file.Record()
	if e != nil {
		t.Fatal(e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, authority.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "keyframe"}}, time.Minute)
	if e != nil || !found || job.JobID != attempt.JobID {
		t.Fatal("repair frame claim", e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	doc, e := m1FrozenDocument(in.Command.Storyboard)
	if e != nil {
		t.Fatal(e)
	}
	output := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: f.wid, ProjectID: doc.ProjectID, TaskID: authority.TaskID, RequestID: authority.RequestID, RunID: authority.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID, Kind: "keyframe", ItemKey: doc.Content.Shots[0].ID, InputDigest: attempt.Metadata.InputDigest, Digest: record.SHA256, FileID: identity.FileID, FileVersionID: identity.VersionID, ByteSize: record.ByteSize, ContentType: record.Media.ContentType, Width: record.Media.Width, Height: record.Media.Height, CreatedAt: f.now()}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		output, e = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	cfg.TaskID = authority.TaskID
	cfg.RepairID = authority.ID
	cfg.Budget = p
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	failPublish := true
	fault := errors.New("synthetic materialization publication fault")
	result := WorkflowStageResult{Status: "succeeded", AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error { return g.lockRepairPublicationSource(ctx, tx, in) }, Publish: func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
		d, e := ai.StepRepairExecutionTx(ctx, aistore.New(tx), controls, p, authority.ID, authority.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "advance"})
		if e != nil {
			return e
		}
		if !d.AllowPublish {
			return kernel.ErrConflict
		}
		if _, e := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file); e != nil {
			return e
		}
		creates := creationstore.New(tx, creationstore.References{})
		if e := creation.PublishStageOutputTx(ctx, creates, output, r.ID); e != nil {
			return e
		}
		if e := rejectRepairSettlementBeforeMaterialization(t, ctx, tx, g, output, r.ID); e != nil {
			return e
		}
		// Probe the SQL backstop independently of the typed builder, including
		// valid rehashed content and an existing but unrelated production run.
		for _, probe := range []string{"digest", "content", "run"} {
			bad, e := creation.BuildRepairFrameMaterialization(authority.ID, doc, output)
			if e != nil {
				return e
			}
			switch probe {
			case "digest":
				bad.Digest = strings.Repeat("0", 64)
			case "content":
				bad.Content.Shots[0].Title = "不属于原确认的新商品"
				bad.Digest, e = creation.ValidateStoryboardContent(bad.Content)
				if e != nil {
					return e
				}
			case "run":
				bad.RunID = version.RunID
			}
			if _, e = tx.ExecContext(ctx, `SAVEPOINT repair_bad_materialization`); e != nil {
				return e
			}
			invalid := creates.InsertRepairMaterialization(ctx, bad)
			if _, e = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT repair_bad_materialization`); e != nil {
				return e
			}
			if invalid == nil {
				return errors.New("forged materialization " + probe + " was accepted")
			}
		}
		_, e = creation.MaterializeRepairFrameTx(ctx, creates, f.wid, authority.ID, func(ctx context.Context) (creation.StoryboardDocument, creation.StageOutput, error) {
			policy, e := g.taskPolicy(ctx, tx)
			if e != nil {
				return doc, output, e
			}
			if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, f.wid, policy.request, doc, g.cfg.Clock()); e != nil {
				return doc, output, e
			}
			actual, found, e := creates.FindStageOutput(ctx, f.wid, job.JobID)
			if e != nil {
				return doc, output, e
			}
			if !found || actual.ID != output.ID {
				return doc, output, kernel.ErrConflict
			}
			publication, found, e := creates.FindStagePublication(ctx, f.wid, job.JobID)
			if e != nil {
				return doc, output, e
			}
			if !found || publication != r.ID {
				return doc, output, kernel.ErrConflict
			}
			if e = assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), f.wid, actual.FileVersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: *doc.Content.Shots[0].KeyframeVersionID}, g.cfg.Clock()); e != nil {
				return doc, output, e
			}
			return doc, actual, nil
		})
		if e == nil && failPublish {
			return fault
		}
		return e
	}}
	action := kernel.NewID()
	locker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer locker.Rollback()
	var lockerPID int
	if e = locker.QueryRow(`SELECT pg_backend_pid()`).Scan(&lockerPID); e != nil {
		t.Fatal(e)
	}
	if _, e = locker.Exec(`SELECT id FROM creation_task_repair_origins WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, f.wid, authority.ID); e != nil {
		t.Fatal(e)
	}
	completeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	completed := make(chan error, 1)
	go func() { completed <- backend.Complete(completeCtx, job, action, result) }()
	blocked := false
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if e = f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, lockerPID).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("publication never waited for repair origin")
	}
	_, lockError := locker.Exec(`SELECT id FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE NOWAIT`, f.wid, attempt.ID)
	_ = locker.Rollback()
	e = <-completed
	if lockError != nil {
		t.Fatal("repair publication locked attempt before origin", lockError)
	}
	if !errors.Is(e, fault) {
		t.Fatal("materialization fault was not returned", e)
	}
	var results, publications, bindings, registered int
	e = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_results WHERE job_id=$1),(SELECT count(*) FROM creation_stage_publications WHERE job_id=$1),(SELECT count(*) FROM creation_repair_frame_materializations WHERE repair_id=$2),(SELECT count(*) FROM file_versions WHERE id=$3)`, job.JobID, authority.ID, identity.VersionID).Scan(&results, &publications, &bindings, &registered)
	if e != nil || results != 0 || publications != 0 || bindings != 0 || registered != 0 {
		t.Fatal("failed materialization left partial publication", results, publications, bindings, registered, e)
	}
	if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("publication failure reset credits or native usage")
	}
	failPublish = false
	if e = backend.Complete(ctx, job, action, result); e != nil {
		t.Fatal("repair frame publication", e)
	}
	if e = backend.Complete(ctx, job, action, result); e != nil {
		t.Fatal("repair frame publication replay", e)
	}
	if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("materialization changed credits or native usage")
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		m, found, e := creationstore.New(tx, creationstore.References{}).FindRepairMaterialization(ctx, f.wid, authority.ID)
		if e != nil {
			return e
		}
		if !found || m.FrameOutputID != output.ID || m.FrameVersionID != identity.VersionID || m.FrameSHA256 != record.SHA256 || m.SourceDigest != doc.Digest || m.Digest == doc.Digest {
			return kernel.ErrConflict
		}
		return nil
	}); e != nil {
		t.Fatal("missing exact repair materialization", e)
	}
	for _, query := range []string{`UPDATE creation_repair_frame_materializations SET content_source=content_source`, `DELETE FROM creation_repair_frame_materializations`, `TRUNCATE creation_repair_frame_materializations`} {
		if _, e = f.db.Exec(query); e == nil {
			t.Fatal("repair materialization was mutable")
		}
	}

	// A still-unconsumed repair frame must reject the sibling repair's closure.
	// Both attempts deliberately share the same original unit and capability.
	t.Run("sibling closure cannot suppress this repair frame", func(t *testing.T) {
		_, siblingPolicy, siblingControls, sibling, peerAttempts := repairExecutionForSource(t, f, cfg, admin, version, event, "repair-materialization-sibling-close", true)
		e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			store := aistore.New(tx)
			if e := ai.AuthorizeRepairExecutionTx(ctx, store, siblingPolicy, sibling, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
				return e
			}
			if _, e := ai.QueueExecutionTx(ctx, store, siblingControls, siblingPolicy, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: peerAttempts[0].ID, ItemKey: sibling.ID}); e != nil {
				return e
			}
			_, e := ai.StepRepairExecutionTx(ctx, store, siblingControls, siblingPolicy, sibling.ID, sibling.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: peerAttempts[0].ID, Kind: "cancel"})
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
		var proof string
		if e = f.db.QueryRow(`SELECT event_id::text FROM ai_execution_control_outbox WHERE attempt_id=$1 AND kind='canceled'`, peerAttempts[0].ID).Scan(&proof); e != nil {
			t.Fatal(e)
		}
		accepted := errors.New("sibling closure was accepted")
		e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			result, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, f.wid, job.JobID)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			e = creationstore.New(tx, creationstore.References{}).SuppressStageOutput(ctx, output, result, proof)
			if e == nil {
				return accepted
			}
			return e
		})
		if e == nil || !strings.Contains(e.Error(), "CREATION_STAGE_SUPPRESSION_SOURCE_INVALID") {
			t.Fatalf("sibling closure accepted for unconsumed repair frame: %v", e)
		}
	})

	t.Run("repair completion preserves original billable unit", func(t *testing.T) {
		financial := marketingRepairFinancialSnapshot(t, f)
		var expected billing.PlatformRepairStageAuthorization
		if e := f.db.QueryRow(`SELECT id::text,unit_id::text,line_key,logical_unit_id::text,repair_scope_id::text,quantity,original_action_id::text FROM billing_platform_repair_stages WHERE workspace_id=$1 AND request_id=$2 AND capability_code='image.generate'`, f.wid, authority.ID).Scan(&expected.ID, &expected.UnitID, &expected.LineKey, &expected.LogicalUnitID, &expected.RepairScopeID, &expected.Quantity, &expected.OriginalActionID); e != nil {
			t.Fatal(e)
		}
		expireRepairLicenseDuringControlWait(t, f, g, output)
		expireOnlyRepairRequestReference(t, f, g, output)
		probeRepairAccountingSQL(t, f, authority, output)
		faultRepairAccountingConsumption(t, f, g, output)
		accounting := g.accounting()
		if e := accounting.Reconcile(ctx); e != nil {
			t.Fatal("covered repair completion", e)
		}
		if e := accounting.Reconcile(ctx); e != nil {
			t.Fatal("covered repair completion replay", e)
		}
		if !reflect.DeepEqual(financial, marketingRepairFinancialSnapshot(t, f)) {
			t.Fatal("covered repair changed merchant or native financial facts")
		}
		if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			proof, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, f.wid, job.JobID)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			receipt, found, e := billingstore.New(tx).ReadSettlementAction(ctx, f.wid, proof)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			fact := receipt.Fact
			if receipt.UnitID != expected.UnitID || receipt.LineKey != expected.LineKey || fact.Kind != "complete" || fact.Reason != "quality_repair" || fact.LogicalUnitID != expected.LogicalUnitID || fact.RepairScopeID != expected.RepairScopeID || fact.AuthorizationID != expected.ID || fact.OriginalActionID != expected.OriginalActionID || fact.Quantity != "1" || fact.OutputID != output.ID || fact.OutputDigest != output.Digest || fact.ProofID != proof {
				t.Errorf("repair completion lost exact original authority: %+v", receipt)
			}
			if receipt.Charged != 0 || receipt.Released != 0 || receipt.Returned != 0 || receipt.WaivedCredits != 0 || receipt.MeteredQuantity != "0" || receipt.ChargeLedgerID != "" || receipt.ReleaseLedgerID != "" || receipt.ReturnLedgerID != "" {
				t.Errorf("repair completion was billed again: %+v", receipt)
			}
			consumed, e := creationstore.New(tx, creationstore.References{}).StageConsumed(ctx, f.wid, output.ID)
			if e != nil {
				return e
			}
			if !consumed {
				t.Error("repair settlement missing consumption receipt")
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	})
	t.Run("new video completes original repair quantity", func(t *testing.T) { verifyRepairVideoAccounting(t, f, g, authority, output) })

}
