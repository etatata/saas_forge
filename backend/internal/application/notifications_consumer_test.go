package application

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestNotificationConsumerRestoresCommittedCheckpointAcrossInstances(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx := context.Background()
	service := NewTaskNotifications(f.transactions)
	if processed, err := service.ProcessNext(ctx); err != nil || !processed {
		t.Fatal(processed, err)
	}
	var receipt, after, upper string
	var revision int
	if err := f.db.QueryRow(`SELECT (SELECT id::text FROM ops_notification_receipts WHERE event_id=$1),after_event_id::text,upper_event_id::text,revision FROM ops_notification_sweeps WHERE source_kind='task_outcome'`, event).Scan(&receipt, &after, &upper, &revision); err != nil || after != event || upper != event || revision != 1 {
		t.Fatal("checkpoint detached from original delivery", after, upper, revision, err)
	}
	restarted := NewTaskNotifications(f.transactions)
	if processed, err := restarted.ProcessNext(ctx); err != nil || processed {
		t.Fatal("restart did not finish original bounded pass", processed, err)
	}
	if processed, err := restarted.ProcessNext(ctx); err != nil || !processed {
		t.Fatal("next pass did not revisit committed history", processed, err)
	}
	var original string
	var count, tasks int
	if err := f.db.QueryRow(`SELECT id::text,(SELECT count(*) FROM ops_notification_receipts),(SELECT count(*) FROM creation_video_tasks) FROM ops_notification_receipts WHERE event_id=$1`, event).Scan(&original, &count, &tasks); err != nil || original != receipt || count != 1 || tasks != 1 {
		t.Fatal("pass replay duplicated receipt or task", original, count, tasks, err)
	}
}

func TestNotificationConsumerCheckpointFaultRollsBackDeliveryAndCanRecover(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx := context.Background()
	if _, err := f.db.Exec(`CREATE FUNCTION synthetic_notification_sweep_fault()RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'synthetic checkpoint fault';END$$;CREATE TRIGGER synthetic_notification_sweep_fault BEFORE UPDATE ON ops_notification_sweeps FOR EACH ROW EXECUTE FUNCTION synthetic_notification_sweep_fault()`); err != nil {
		t.Fatal(err)
	}
	service := NewTaskNotifications(f.transactions)
	if processed, err := service.ProcessNext(ctx); err == nil || processed {
		t.Fatal("failed checkpoint returned processed receipt", processed, err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_notification_receipts)+(SELECT count(*) FROM ops_notification_sweeps)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("checkpoint failure left partial notification", count, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION synthetic_notification_sweep_fault() CASCADE`); err != nil {
		t.Fatal(err)
	}
	if processed, err := service.ProcessNext(ctx); err != nil || !processed {
		t.Fatal("same source could not recover", processed, err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_notification_receipts WHERE event_id=$1`, event).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestNotificationConsumersSerializeCheckpointAndDoNotDuplicateOneEvent(t *testing.T) {
	f, _, _ := failedNotificationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	type result struct {
		processed bool
		err       error
	}
	done := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() { p, e := NewTaskNotifications(f.transactions).ProcessNext(ctx); done <- result{p, e} }()
	}
	processed := 0
	for i := 0; i < 2; i++ {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.processed {
			processed++
		}
	}
	var receipts, revision int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_notification_receipts),revision FROM ops_notification_sweeps WHERE source_kind='task_outcome'`).Scan(&receipts, &revision); err != nil || processed != 1 || receipts != 1 || revision != 2 {
		t.Fatal("competing consumers lost checkpoint serialization", processed, receipts, revision, err)
	}
}

// This second real request is prepared before the late-commit transaction. It
// is a source fixture, not a task created by notification delivery.
func prepareSecondNotificationTask(t *testing.T, f admissionFixture) string {
	t.Helper()
	ctx := context.Background()
	second := f
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		second.project, _, err = f.creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), f.wid, f.session.UserID, "通知迟提交来源项目", "notification-second-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft := second.save(t, "notification-second-input", "合成迟提交输入", "0")
	admitted, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: second.project, DraftID: draft.ID, Revision: draft.Revision, Key: "notification-second-send"})
	if err != nil {
		t.Fatal(err)
	}
	var intent creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		intent, err = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: second.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var tier string
	if err := f.db.QueryRow(`SELECT tier_id::text FROM platform_capability_tier_versions WHERE state='published' ORDER BY created_at,id LIMIT 1`).Scan(&tier); err != nil {
		t.Fatal(err)
	}
	quote := QuoteRequest{ID: "notification-second-quote", WorkspaceID: f.wid, ProjectRef: second.project, ConfirmationID: intent.ConfirmationID, TierID: tier, Quantity: "1"}
	if _, err := f.service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, second.project, quote.ID, "notification-second-confirm"); err != nil {
		t.Fatal(err)
	}
	job, found, err := workflowstore.NewLeases(f.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found || job.VideoTaskID != admitted.VideoTaskID {
		t.Fatal(found, job, err)
	}
	if _, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: kernel.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"}); err != nil {
		t.Fatal(err)
	}
	return admitted.VideoTaskID
}

func TestNotificationConsumerFindsLateCommitBehindFrozenCursor(t *testing.T) {
	f, g, _ := failedGraphNotificationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	secondTask := prepareSecondNotificationTask(t, f)
	late, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Rollback()
	second, err := f.service.ReconcileTaskOutcomeTx(ctx, late, f.wid, secondTask, TaskOutcomeTrigger{})
	if err != nil || second.Status != "failed" {
		t.Fatal(second, err)
	}
	var lateEvent string
	var lateAt time.Time
	if err := late.QueryRowContext(ctx, `SELECT id::text,recorded_at FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3`, f.wid, secondTask, second.Revision).Scan(&lateEvent, &lateAt); err != nil {
		t.Fatal(err)
	}
	// Advance the other real task after the second task's event time, while that
	// second event is still uncommitted and therefore invisible to the scanner.
	recoverNotificationGraph(t, f, g)
	job := claimCompose(t, f)
	if _, err := workflowstore.NewLeases(f.transactions).Complete(ctx, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	newer := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
	var newerAt time.Time
	if err := f.db.QueryRow(`SELECT recorded_at FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3`, f.wid, newer.TaskID, newer.Revision).Scan(&newerAt); err != nil || !newerAt.After(lateAt) {
		t.Fatal("fixture did not produce a late commit behind the cursor", lateAt, newerAt, err)
	}
	service := NewTaskNotifications(f.transactions)
	for i := 0; i < 2; i++ {
		if processed, err := service.ProcessNext(ctx); err != nil || !processed {
			t.Fatal("committed first-task history not scanned", i, processed, err)
		}
	}
	if err := late.Commit(); err != nil {
		t.Fatal(err)
	}
	if processed, err := service.ProcessNext(ctx); err != nil || processed {
		t.Fatal("original frozen pass did not end", processed, err)
	}
	restarted := NewTaskNotifications(f.transactions)
	for i := 0; i < 3; i++ {
		if processed, err := restarted.ProcessNext(ctx); err != nil || !processed {
			t.Fatal("next pass lost late committed source", i, processed, err)
		}
	}
	var lateReceipts, receipts, tasks int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_notification_receipts WHERE event_id=$1),(SELECT count(*) FROM ops_notification_receipts),(SELECT count(*) FROM creation_video_tasks)`, lateEvent).Scan(&lateReceipts, &receipts, &tasks); err != nil || lateReceipts != 1 || receipts != 3 || tasks != 2 {
		t.Fatal("late commit was lost or notification inflated task count", lateReceipts, receipts, tasks, err)
	}
}
