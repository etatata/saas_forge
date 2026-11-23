package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"errors"
	"io/fs"
	"testing"
)

func confirmationFixture(t *testing.T, sources ...fs.FS) (admissionFixture, QuoteRequest, creation.Admission, creation.StageIntent) {
	t.Helper()
	return confirmationFixtureWithVideoUnit(t, "", sources...)
}

func confirmationFixtureWithVideoUnit(t *testing.T, unit string, sources ...fs.FS) (admissionFixture, QuoteRequest, creation.Admission, creation.StageIntent) {
	t.Helper()
	f := admissionFixtureFor(t, sources...)
	ctx := context.Background()
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	draft := f.save(t, "quoted-input", "合成报价输入", "0")
	admitted, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "send"})
	if err != nil {
		t.Fatal(err)
	}
	var intent creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		intent, err = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, f.db, "intent-price@example.test")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), CapabilityPublished: true, Route: true, Price: true, Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	req := QuoteRequest{ID: "bound-quote", WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: ids.TierID, Quantity: "1"}
	if _, err := f.service.CreateQuote(ctx, f.session, req); err != nil {
		t.Fatal(err)
	}
	return f, req, admitted, intent
}

func TestConfirmationWhileAwaitingInputKeepsFundsAndExecutionUntouched(t *testing.T) {
	f, quote, admitted, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "supplement-wait-grant", 100); err != nil {
		t.Fatal(err)
	}
	// Exercise compatibility with an already stored, unscoped input wait.
	result, err := f.db.Exec(`UPDATE creation_video_tasks SET status='awaiting_input'
 WHERE workspace_id=$1 AND id=$2 AND execution_scope_id IS NULL AND outcome_revision=0`, f.wid, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows != 1 {
		t.Fatal("could not seed the stored input status", rows, err)
	}
	before := confirmationMoneySnapshot(t, f)
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "old-quote-awaiting-input"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("consumed an earlier quote while awaiting input: %v", err)
	}
	quote.ID = "new-quote-awaiting-input"
	if _, err := f.service.CreateQuote(ctx, f.session, quote); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("created a quote while awaiting input: %v", err)
	}
	if after := confirmationMoneySnapshot(t, f); before != after {
		t.Fatal("blocked input wait changed money or execution", before, after)
	}
}

func TestQuoteIntentBindingRejectsSupersededAndMismatchedReplay(t *testing.T) {
	f, req, admitted, intent := confirmationFixture(t)
	ctx := context.Background()
	var binding billing.QuoteContext
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		binding, err = f.service.billing.QuoteContextTx(ctx, billingstore.New(tx), f.wid, req.ID)
		return err
	}); err != nil || binding.ConfirmationID != intent.ConfirmationID {
		t.Fatal("quote lost confirmed input identity", err)
	}
	checkConfirmationRejections(t, &f, req)
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "intent-grant", 100); err != nil {
		t.Fatal(err)
	}
	alternative := req
	alternative.ID = "alternative-quote"
	if _, err := f.service.CreateQuote(ctx, f.session, alternative); err != nil {
		t.Fatal(err)
	}
	checkConfirmationFailureAtomicity(t, f, req)
	confirmWithCompetingMembers(t, f, req, alternative)
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "confirm"); err != nil {
		t.Fatal(err)
	}
	var runs, jobs, events int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM workflow_outbox)`).Scan(&runs, &jobs, &events); err != nil || runs != 1 || jobs != 1 || events != 1 {
		t.Fatalf("bound confirmation lacks execution: %d/%d/%d %v", runs, jobs, events, err)
	}
	var taskStatus string
	var queuedEvents int
	if err := f.db.QueryRow(`SELECT status,(SELECT count(*) FROM creation_task_events WHERE video_task_id=$1 AND kind='stage_queued') FROM creation_video_tasks WHERE id=$1`, admitted.VideoTaskID).Scan(&taskStatus, &queuedEvents); err != nil || taskStatus != "queued" || queuedEvents != 1 {
		t.Fatalf("task admission and execution disagree: %s/%d %v", taskStatus, queuedEvents, err)
	}
	var taskID, confirmationID, workflowType, stage string
	if err := f.db.QueryRow(`SELECT r.video_task_id::text,r.confirmation_id::text,r.workflow_type,r.stage FROM workflow_runs r JOIN billing_units u ON u.id=r.billing_unit_id AND u.workspace_id=r.workspace_id JOIN workflow_submissions s ON s.billing_unit_id=u.id WHERE u.business_key='quote:bound-quote'`).Scan(&taskID, &confirmationID, &workflowType, &stage); err != nil || taskID != admitted.VideoTaskID || confirmationID != intent.ConfirmationID || workflowType != "marketing_video" || stage != "production" {
		t.Fatal("execution lost accepted task/intent/workflow identity", err)
	}
	if _, err := f.db.Exec(`UPDATE workflow_runs SET billing_unit_id=(SELECT id FROM billing_units WHERE business_key='quote:alternative-quote')`); err == nil {
		t.Fatal("execution retargeted another quote")
	}
	if _, err := f.db.Exec(`DELETE FROM workflow_outbox`); err == nil {
		t.Fatal("execution lost its durable dispatch fact")
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, alternative.ID, "other-confirm"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("same intent consumed a second quote: %v", err)
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		_, err := f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production", Key: "next"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "stale-confirm"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("superseded quote accepted: %v", err)
	}
	var staleEvents int
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_events WHERE kind='confirmation_rejected' AND confirmation_id=$1 AND reason_code='CONFIRMATION_STALE'`, intent.ConfirmationID).Scan(&staleEvents); err != nil || staleEvents != 1 {
		t.Fatal("stale confirmation rejection lost", staleEvents, err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "confirm"); err != nil {
		t.Fatal("supersede lost committed confirmation replay", err)
	}
	if _, err := f.service.CreateQuote(ctx, f.session, req); err != nil {
		t.Fatal("supersede lost original quote replay", err)
	}
	req.ID = "stale-intent-quote"
	if _, err := f.service.CreateQuote(ctx, f.session, req); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("superseded intent quoted: %v", err)
	}
	req.ID = "bound-quote"
	req.ConfirmationID = kernel.NewID()
	if _, err := f.service.CreateQuote(ctx, f.session, req); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("quote key accepted another intent: %v", err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_reservations`).Scan(&count); err != nil || count != 1 {
		t.Fatal("rejected intent reserved funds", count, err)
	}
}
