package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/pquerna/otp/totp"
)

func TestMarketingAdmissionFreezesWaitOnceInItsTransaction(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "wait-policy", "合成等待期限用例", "0")
	input := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "first-quote-wait"}
	first, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input)
	if err != nil {
		t.Fatal(err)
	}
	type window struct {
		id, reason                  string
		timeoutVersion, leadVersion int64
		opened, reminder, deadline  time.Time
	}
	read := func(task string) window {
		t.Helper()
		var w window
		err := f.db.QueryRow(`SELECT id::text,kind,timeout_version,reminder_version,opened_at,remind_at,expires_at
 FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND task_revision=0`, f.wid, task).Scan(&w.id, &w.reason, &w.timeoutVersion, &w.leadVersion, &w.opened, &w.reminder, &w.deadline)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	before := read(first.VideoTaskID)
	if before.reason != "quote" || before.timeoutVersion != 1 || before.leadVersion != 1 || before.reminder.Sub(before.opened) != 48*time.Hour || before.deadline.Sub(before.opened) != 72*time.Hour {
		t.Fatalf("wrong initial wait: %+v", before)
	}
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	operator := waitPolicyOperator(t, f)
	publish := func(key, value string) {
		t.Helper()
		draft, err := parameters.SaveOperationParameterDraft(ctx, operator, key, "1", json.RawMessage(value), "合成等待策略验收")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parameters.PublishOperationParameter(ctx, operator, key, draft.Version); err != nil {
			t.Fatal(err)
		}
	}
	publish("user_inactive_timeout_hours", "96")
	publish("user_inactive_reminder_hours", "36")
	if current := read(first.VideoTaskID); current != before {
		t.Fatalf("publication changed the existing wait: before=%+v after=%+v", before, current)
	}
	if replay, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input); err != nil || replay.VideoTaskID != first.VideoTaskID || read(first.VideoTaskID) != before {
		t.Fatal("admission replay changed the frozen wait", replay, err)
	}
	input.Key = "another-quote-wait"
	second, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input)
	if err != nil {
		t.Fatal(err)
	}
	if latest := read(second.VideoTaskID); latest.id == before.id || latest.timeoutVersion != 2 || latest.leadVersion != 2 || latest.deadline.Sub(latest.opened) != 96*time.Hour || latest.reminder.Sub(latest.opened) != 60*time.Hour {
		t.Fatalf("new wait used old parameter version: %+v", latest)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION reject_task_wait() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_WAIT_INSERT_FAILURE'; END $$;
 CREATE TRIGGER reject_task_wait BEFORE INSERT ON creation_task_waits FOR EACH ROW EXECUTE FUNCTION reject_task_wait()`); err != nil {
		t.Fatal(err)
	}
	input.Key = "rolled-back-quote-wait"
	if admission, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input); err == nil || admission.VideoTaskID != "" {
		t.Fatal("admission escaped failed wait insert", admission, err)
	}
	var taskCount, requestCount, waitCount int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks),
 (SELECT count(*) FROM creation_requests), (SELECT count(*) FROM creation_task_waits)`).Scan(&taskCount, &requestCount, &waitCount); err != nil || taskCount != 2 || requestCount != 2 || waitCount != 2 {
		t.Fatal("wait write failure left a partial admission", taskCount, requestCount, waitCount, err)
	}
	if _, err := f.db.Exec(`UPDATE creation_task_waits SET expires_at=expires_at+interval '1 hour' WHERE id=$1`, before.id); err == nil {
		t.Fatal("published wait deadline could be changed")
	}
	if read(first.VideoTaskID) != before {
		t.Fatal("original wait changed after rollback")
	}
}

func waitPolicyOperator(t *testing.T, f admissionFixture) identity.Session {
	t.Helper()
	ctx := context.Background()
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{
		AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)),
		MerchantOrigin: f.auth.Origin(identity.Merchant), AdminOrigin: f.auth.Origin(identity.Admin),
		OperatorRef: "synthetic-wait-policy", Now: f.now,
	}))
	if err != nil {
		t.Fatal(err)
	}
	const email, password = "wait-policy@example.test", "synthetic-wait-policy-only"
	enrollment, err := auth.ProvisionAdmin(ctx, email, password, []string{identity.PermissionOperationConfigure})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, f.now(), enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal("invalid synthetic enrollment")
	}
	code, err := totp.GenerateCode(uri.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal(err)
	}
	operator, _, err := auth.Login(ctx, identity.Admin, email, password, code, "wait-policy")
	if err != nil {
		t.Fatal(err)
	}
	return operator
}

type waitTestClock struct {
	*creationstore.Store
	at time.Time
}

func (s waitTestClock) DBNow(context.Context) (time.Time, error) { return s.at, nil }

func TestTaskWaitExpiryRecordsOneTerminalEventWithoutWalletAccess(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "wait-expiry", "合成任务超期", "0")
	input := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "expiring-quote-wait"}
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input)
	if err != nil {
		t.Fatal(err)
	}
	var wait string
	var deadline time.Time
	if err := f.db.QueryRow(`SELECT id::text,expires_at FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2`, f.wid, task.VideoTaskID).Scan(&wait, &deadline); err != nil {
		t.Fatal(err)
	}
	expire := func(at time.Time) error {
		return f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), at}, f.wid, wait)
		})
	}
	assert := func(wantStatus string, wantRevision, wantEvents int) {
		t.Helper()
		var status string
		var revision, events, ledger int
		if err := f.db.QueryRow(`SELECT t.status,t.outcome_revision,
 (SELECT count(*) FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id WHERE e.video_task_id=t.id),
 (SELECT count(*) FROM billing_ledger WHERE workspace_id=t.workspace_id AND kind='generation_release')
 FROM creation_video_tasks t WHERE t.id=$1`, task.VideoTaskID).Scan(&status, &revision, &events, &ledger); err != nil || status != wantStatus || revision != wantRevision || events != wantEvents || ledger != 0 {
			t.Fatalf("wrong expiry effects: status=%s revision=%d events=%d ledger=%d err=%v", status, revision, events, ledger, err)
		}
	}
	if err := expire(deadline.Add(-time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	assert("awaiting_confirmation", 0, 0)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_wait_outbox() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_WAIT_OUTBOX_FAILURE'; END $$;
 CREATE TRIGGER reject_wait_outbox BEFORE INSERT ON creation_task_outcome_outbox FOR EACH ROW EXECUTE FUNCTION reject_wait_outbox()`); err != nil {
		t.Fatal(err)
	}
	if err := expire(deadline); err == nil {
		t.Fatal("expiry reported success despite outbox failure")
	}
	assert("awaiting_confirmation", 0, 0)
	if _, err := f.db.Exec(`DROP TRIGGER reject_wait_outbox ON creation_task_outcome_outbox`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := expire(deadline); err != nil {
			t.Fatal(err)
		}
	}
	assert("user_not_continued", 1, 1)
	if _, err := f.db.Exec(`UPDATE creation_video_tasks SET status='awaiting_confirmation' WHERE workspace_id=$1 AND id=$2`, f.wid, task.VideoTaskID); err == nil {
		t.Fatal("expired task could be reopened outside an authorized lifecycle transition")
	}
}

func TestTaskWaitReminderCreatesOneNotificationWithoutChangingWait(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "wait-reminder", "合成到期前提醒", "0")
	input := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "quote-wait-reminder"}
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, input)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	var reminder, expiry time.Time
	if err := f.db.QueryRow(`SELECT id::text,remind_at,expires_at FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2`, f.wid, task.VideoTaskID).Scan(&id, &reminder, &expiry); err != nil {
		t.Fatal(err)
	}
	notify := func(at time.Time) error {
		return f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			return remindTaskWaitTx(ctx, tx, waitTestClock{creationstore.New(tx, creationstore.References{}), at}, f.wid, id)
		})
	}
	check := func(want int) {
		t.Helper()
		var count, revision int
		var storedExpiry time.Time
		if err := f.db.QueryRow(`SELECT
 (SELECT count(*) FROM ops_notification_receipts WHERE workspace_id=$1 AND video_task_id=$2 AND recipient_id=$3 AND kind='wait_reminder' AND outcome='delivered'),
 t.outcome_revision,w.expires_at FROM creation_video_tasks t JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id
 WHERE t.workspace_id=$1 AND t.id=$2 AND w.id=$4`, f.wid, task.VideoTaskID, f.session.UserID, id).Scan(&count, &revision, &storedExpiry); err != nil || count != want || revision != 0 || !storedExpiry.Equal(expiry) {
			t.Fatal("reminder changed the active wait or produced the wrong notification count", count, revision, storedExpiry, err)
		}
	}
	if err := notify(reminder.Add(-time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	check(0)
	if _, err := f.db.Exec(`INSERT INTO creation_task_wait_reminders(wait_id,occurred_at) VALUES($1,$2)`, id, reminder); err == nil {
		t.Fatal("a reminder without its notification receipt could commit")
	}
	for _, at := range []time.Time{reminder, reminder, expiry} {
		if err := notify(at); err != nil {
			t.Fatal(err)
		}
	}
	check(1)
	var exact bool
	if err := f.db.QueryRow(`SELECT scope_id IS NULL AND revision=0 AND cycle=0 FROM ops_notification_receipts WHERE wait_reminder_id=$1`, id).Scan(&exact); err != nil || !exact {
		t.Fatal("initial wait reminder invented an execution scope or revision", exact, err)
	}
}

func TestNotificationConsumerFindsDueWaitReminderFromStorage(t *testing.T) {
	f := admissionFixtureFor(t)
	task := scheduleDueQuoteReminder(t, f)
	ctx := context.Background()
	worker := NewTaskNotifications(f.transactions)
	if processed, err := worker.ProcessNext(ctx); err != nil || !processed {
		t.Fatal("consumer missed a due wait", processed, err)
	}
	if processed, err := worker.ProcessNext(ctx); err != nil || processed {
		t.Fatal("consumer duplicated a due wait", processed, err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_notification_receipts WHERE workspace_id=$1 AND video_task_id=$2 AND kind='wait_reminder'`, f.wid, task).Scan(&count); err != nil || count != 1 {
		t.Fatal("consumer did not persist exactly one reminder", count, err)
	}
}

func TestNotificationConsumerDeliversDueWaitAlongsideOutcome(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	task := scheduleDueQuoteReminder(t, f)
	ctx := context.Background()
	if processed, err := NewTaskNotifications(f.transactions).ProcessNext(ctx); err != nil || !processed {
		t.Fatal("consumer missed committed work", processed, err)
	}
	var reminders, outcomes int
	if err := f.db.QueryRow(`SELECT
 (SELECT count(*) FROM ops_notification_receipts WHERE workspace_id=$1 AND video_task_id=$2 AND kind='wait_reminder' AND outcome='delivered'),
 (SELECT count(*) FROM ops_notification_receipts WHERE workspace_id=$1 AND event_id=$3 AND kind='failed' AND outcome='delivered')`, f.wid, task, event).Scan(&reminders, &outcomes); err != nil || reminders != 1 || outcomes != 1 {
		t.Fatal("one worker turn did not deliver both confirmed sources", reminders, outcomes, err)
	}
}

func scheduleDueQuoteReminder(t *testing.T, f admissionFixture) string {
	t.Helper()
	ctx := context.Background()
	draft := f.save(t, "consumer-wait", "合成提醒扫描", "0")
	task, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "scheduled-reminder"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := creationstore.New(tx, creationstore.References{})
		now, err := store.DBNow(ctx)
		if err != nil {
			return err
		}
		return recordTaskWaitTx(ctx, tx, waitTestClock{store, now.Add(-49 * time.Hour)}, f.wid, task.VideoTaskID, creation.WaitForQuote)
	}); err != nil {
		t.Fatal(err)
	}
	return task.VideoTaskID
}

func TestPartialCompletionOpensOneRecoveryWait(t *testing.T) {
	for _, tc := range []struct {
		name    string
		partial bool
		want    int
	}{{"partial", true, 1}, {"no checkpoint", false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			f, leases, graph := dagFixture(t)
			ctx := context.Background()
			if tc.partial {
				finishDAGNode(t, f, claimDAGNode(t, leases), "succeeded")
				if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			finishDAGNode(t, f, claimDAGNode(t, leases), "failed")
			for range 2 {
				if outcome := reconcileTask(t, f, graph.Scope.TaskID, TaskOutcomeTrigger{}); outcome.Status != "failed" {
					t.Fatal("fixture did not fail", outcome)
				}
			}
			var count int
			if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND kind='recovery'`, f.wid, graph.Scope.TaskID).Scan(&count); err != nil || count != tc.want {
				t.Fatal("wrong number of partial-result waits", count, err)
			}
		})
	}
}

func openRecoveryWaitAt(t *testing.T, f admissionFixture, task string, untilExpiry time.Duration) (creation.TaskOutcome, time.Time) {
	t.Helper()
	ctx := context.Background()
	var waiting creation.TaskOutcome
	var deadline time.Time
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		waiting, err = f.service.reconcileTaskOutcomeTx(ctx, tx, f.wid, task, TaskOutcomeTrigger{}, false)
		if err != nil {
			return err
		}
		store := creationstore.New(tx, creationstore.References{})
		now, err := store.DBNow(ctx)
		if err != nil {
			return err
		}
		if err := recordTaskWaitTx(ctx, tx, waitTestClock{store, now.Add(untilExpiry - 72*time.Hour)}, f.wid, task, creation.WaitForRecovery); err != nil {
			return err
		}
		deadline, err = store.CurrentTaskWaitDeadline(ctx, f.wid, task, creation.WaitForRecovery)
		return err
	}); err != nil || waiting.Status != "failed" {
		t.Fatal("fixture did not open a funded recovery wait", waiting, err)
	}
	return waiting, deadline
}

func TestNotificationConsumerExpiresScopedRecoveryWaitBeforeFundsSweep(t *testing.T) {
	f, graph := failedStoryboardDAGFixture(t, true)
	ctx := context.Background()
	wid, task := f.wid, graph.Scope.TaskID
	waiting, _ := openRecoveryWaitAt(t, f, task, 0)
	input := DAGRecoveryInput{GraphID: graph.ID, SourceCycle: graph.CurrentCycle, ActionID: kernel.NewID()}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, wid, input, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) {
		return true, nil
	}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("ordinary recovery could use the expired wait before its sweep", err)
	}
	walletSnapshot := marketingRepairFinancialSnapshot(t, f)
	worker := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
	lockCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	unlockWallet, _ := holdConfirmationWallet(t, lockCtx, f, false)
	processed, err := worker.ProcessNext(lockCtx)
	unlockWallet()
	if err != nil || !processed {
		t.Fatal("scoped expiry did not proceed while funds were locked", processed, err)
	}
	var revision, expiryEvents, fundsProgress int
	var status, scope string
	if err := f.db.QueryRow(`SELECT t.status,t.outcome_revision,t.execution_scope_id::text,
 (SELECT count(*) FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id WHERE e.video_task_id=t.id AND e.wait_id IS NOT NULL),
 (SELECT count(*) FROM billing_task_wait_release_progress)
 FROM creation_video_tasks t WHERE t.workspace_id=$1 AND t.id=$2`, wid, task).Scan(&status, &revision, &scope, &expiryEvents, &fundsProgress); err != nil ||
		status != "user_not_continued" || int64(revision) != waiting.Revision+1 || scope != graph.RootJobID || expiryEvents != 1 || fundsProgress != 0 {
		t.Fatal("scoped expiry lost its exact task, scope or outbox", status, revision, scope, expiryEvents, fundsProgress, err)
	}
	if !reflect.DeepEqual(walletSnapshot, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("expiry transition changed funds before the independent consumer")
	}
	if processed, err := worker.ProcessNext(ctx); err != nil || !processed {
		t.Fatal("funds sweep did not consume the committed expiry", processed, err)
	}
	if reflect.DeepEqual(walletSnapshot, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("separate funds sweep did not release the original unused funding")
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND wait_id IS NOT NULL`, wid, task).Scan(&expiryEvents); err != nil || expiryEvents != 1 {
		t.Fatal("notification retry duplicated the expiry", expiryEvents, err)
	}
}

func TestTaskWaitBlocksDAGRecoveryThatCrossesItsFrozenDeadline(t *testing.T) {
	f, graph := failedStoryboardDAGFixture(t, true)
	waiting, deadline := openRecoveryWaitAt(t, f, graph.Scope.TaskID, 2*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	checked := false
	input := DAGRecoveryInput{GraphID: graph.ID, SourceCycle: graph.CurrentCycle, ActionID: kernel.NewID()}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, input, func(ctx context.Context, tx *sql.Tx, _ workflow.DAGReuseCandidate) (bool, error) {
		checked = true
		_, err := tx.ExecContext(ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM ($1::timestamptz-clock_timestamp()))))`, deadline)
		return true, err
	}); !checked || !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("new recovery crossed the original deadline", checked, err)
	}
	var cycle, revision int64
	var receipts int
	if err := f.db.QueryRow(`SELECT g.current_cycle,t.outcome_revision,
 (SELECT count(*) FROM workflow_dag_recoveries r WHERE r.workspace_id=g.workspace_id AND r.graph_id=g.id)
 FROM workflow_dags g JOIN creation_video_tasks t ON t.workspace_id=g.workspace_id AND t.id=$2
 WHERE g.id=$1`, graph.ID, waiting.TaskID).Scan(&cycle, &revision, &receipts); err != nil || cycle != graph.CurrentCycle || revision != waiting.Revision || receipts != 0 {
		t.Fatal("expired recovery left partial execution or an action receipt", cycle, revision, receipts, err)
	}
}

func TestExpiredTaskWaitReleasesOnlyUnusedOriginalCreditsOnce(t *testing.T) {
	for _, unit := range []string{"second", "shot"} {
		t.Run(unit, func(t *testing.T) { verifyExpiredTaskWaitRecovery(t, unit) })
	}
}

func verifyExpiredTaskWaitRecovery(t *testing.T, videoUnit string) {
	t.Helper()
	f, graph := failedStoryboardDAGFixture(t, true, videoUnit)
	ctx := context.Background()
	wid, task := f.wid, graph.Scope.TaskID
	budget, err := f.service.GetMarketingBudget(ctx, f.session, wid, f.project, task)
	if err != nil || len(budget.Lines) != 2 {
		t.Fatal("expected video and keyframe lines in the original budget", budget, err)
	}
	line, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		t.Fatal(err)
	}
	completedQuantity, releasedQuantity := "3", "6"
	if videoUnit == "shot" {
		completedQuantity, releasedQuantity = "1", "2"
	}
	otherLine, err := m1StageLine(budget.Lines, "image.generate")
	if err != nil {
		t.Fatal(err)
	}
	var original billing.SettlementReceipt
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		quote, err := store.GenerationQuoteID(ctx, wid, budget.BaseUnitID)
		if err != nil {
			return err
		}
		creates := creationstore.New(tx, creationstore.References{})
		outputs, err := creates.ListTaskStageOutputs(ctx, wid, task)
		if err != nil || len(outputs) != 1 {
			t.Fatalf("expected one published clip: %+v, %v", outputs, err)
		}
		out := outputs[0]
		original, err = f.service.billing.ApplySettlementTx(ctx, store, wid, quote, line.Key, out.ResultID, out.ResultID, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: out.Output.ID, OutputID: out.Output.ID,
				OutputDigest: out.Output.Digest, RepairScopeID: budget.ID, Quantity: completedQuantity, ProofID: out.ResultID, PolicyVersion: billing.M1SettlementPolicy}, nil
		})
		if err != nil {
			return err
		}
		return creates.ConsumeStageOutput(ctx, out.Output, out.ResultID)
	})
	if err != nil || original.Charged <= 0 {
		t.Fatal("fixture did not settle original usage", original, err)
	}
	// Reserve both original attempts before either response becomes uncertain.
	providerNow := time.Now().UTC()
	reserveOriginal := func(job string, line billing.QuoteLineSnapshot) string {
		selection := taskWaitLineSelection(t, f, line)
		var attempt ai.Attempt
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var err error
			attempt, err = ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: wid, RunID: graph.Scope.RunID, JobID: job, UnitID: budget.BaseUnitID, Number: 1, Selection: selection}, providerNow)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			store := aistore.New(tx)
			policy := ai.ExecutionBudgetPolicy{Reference: kernel.NewID(), LimitMicros: 100, MaxCalls: 1, AccountSlots: 2,
				Provider: selection.Provider, AccountRef: selection.AccountRef, Region: selection.Region}
			return ai.ReserveExecutionTx(ctx, store, policy, ai.ExecutionReservation{WorkspaceID: wid, AttemptID: attempt.ID, Reference: policy.Reference, Micros: 10})
		}); err != nil {
			t.Fatal(err)
		}
		return attempt.ID
	}
	var previewRoot string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_jobs WHERE workspace_id=$1 AND run_id=$2 AND job_key='stage_start'`, wid, graph.Scope.RunID).Scan(&previewRoot); err != nil {
		t.Fatal(err)
	}
	videoAttempt := reserveOriginal(graph.RootJobID, line)
	keyframeAttempt := reserveOriginal(previewRoot, otherLine)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		for _, id := range []string{videoAttempt, keyframeAttempt} {
			permitted, err := ai.BeginSubmissionTx(ctx, store, wid, id, providerNow)
			if err != nil || !permitted {
				t.Fatalf("fixture could not record submitting permit: %v", err)
			}
		}
		for _, id := range []string{videoAttempt, keyframeAttempt} {
			if err := ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: wid, AttemptID: id, State: "unknown", ObservedAt: providerNow}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	observeFailure := func(attempt, external string) {
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			store := aistore.New(tx)
			if _, err := ai.RecordExternalIdentityTx(ctx, store, wid, attempt, external, providerNow); err != nil {
				return err
			}
			return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: wid, AttemptID: attempt, State: "failed", ExternalID: external, ObservedAt: providerNow})
		}); err != nil {
			t.Fatal(err)
		}
	}
	release := func(event string) error {
		return f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := f.service.releaseExpiredTaskWaitTx(ctx, tx, wid, event)
			return err
		})
	}
	if err := release(kernel.NewID()); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("missing expiry proof could close funded range", err)
	}
	out := reconcileTask(t, f, task, TaskOutcomeTrigger{})
	if out.Status != "failed" {
		t.Fatal("fixture did not await recovery", out)
	}
	var event string
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := creationstore.New(tx, creationstore.References{})
		var wait string
		var deadline time.Time
		if err := tx.QueryRowContext(ctx, `SELECT id::text,expires_at FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND task_revision=$3`, wid, task, out.Revision).Scan(&wait, &deadline); err != nil {
			return err
		}
		if err := creation.ExpireTaskWaitTx(ctx, waitTestClock{store, deadline}, wid, wait); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT id::text FROM creation_task_outcome_events WHERE wait_id=$1`, wait).Scan(&event)
	})
	if err != nil {
		t.Fatal(err)
	}
	beforeUnknown := marketingRepairFinancialSnapshot(t, f)
	worker := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
	lockCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, project := range []bool{true, false} {
		releaseLock, _ := holdConfirmationWallet(t, lockCtx, f, project)
		if _, err := worker.ProcessNext(lockCtx); err != nil {
			t.Fatal("worker blocked on a busy project or wallet", err)
		}
		releaseLock()
		var count int
		if err := f.db.QueryRow(`SELECT count(*) FROM billing_task_wait_release_progress WHERE expiry_event_id=$1`, event).Scan(&count); err != nil || count != 0 {
			t.Fatal("worker acknowledged a release before acquiring its locks", count, err)
		}
	}
	if _, err := worker.ProcessNext(ctx); err != nil {
		t.Fatal("worker failed to process committed expiry", err)
	}
	var scheduled bool
	if err := f.db.QueryRow(`SELECT next_attempt_at>clock_timestamp() AND completed_at IS NULL FROM billing_task_wait_release_progress WHERE expiry_event_id=$1`, event).Scan(&scheduled); err != nil || !scheduled {
		t.Fatal("unknown attempt did not durably schedule a later funds check", scheduled, err)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(beforeUnknown, after) {
		t.Fatal("expiry released funding or native exposure while the submission was unknown")
	}
	if _, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, event, "1", "", "unknown-remainder"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("unknown original submission provided new funding authority", err)
	}
	observeFailure(videoAttempt, "synthetic-wait-video-failed")
	if _, err := f.db.Exec(`UPDATE billing_task_wait_release_progress SET next_attempt_at=clock_timestamp() WHERE expiry_event_id=$1`, event); err != nil {
		t.Fatal(err)
	}
	beforeRetry := marketingRepairFinancialSnapshot(t, f)
	// Load the first page with candidates in one busy project. The authentic
	// expiry below still goes through its regular event, scope and wallet checks.
	peer := f
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, wid, func(tx *sql.Tx) error {
		var err error
		peer.project, _, err = f.creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), wid, f.session.UserID, "释放补扫竞争项目", "wait-release-busy-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var view string
	if err := f.db.QueryRow(`SELECT pg_get_viewdef('billing_task_wait_release_sources'::regclass)`).Scan(&view); err != nil {
		t.Fatal(err)
	}
	baseView := `CREATE OR REPLACE VIEW billing_task_wait_release_sources AS ` + strings.TrimSuffix(strings.TrimSpace(view), ";")
	if _, err := f.db.Exec(baseView + ` UNION ALL
 SELECT p.workspace_id,NULL::uuid,p.id,('00000000-0000-4000-8000-'||lpad(n::text,12,'0'))::uuid,'1970-01-01'::timestamptz,
  NULL::uuid,NULL::uuid,NULL::uuid,NULL::jsonb
 FROM projects p CROSS JOIN generate_series(1,16) n WHERE p.id='` + peer.project + `'::uuid`); err != nil {
		t.Fatal(err)
	}
	releasePeer, _ := holdConfirmationWallet(t, lockCtx, peer, true)
	worker = NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
	if _, err := worker.ProcessNext(lockCtx); err != nil || !reflect.DeepEqual(beforeRetry, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("worker did not skip the busy candidate page", err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION reject_wait_release_progress() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_WAIT_RELEASE_PROGRESS_FAILURE'; END $$;
 CREATE TRIGGER reject_wait_release_progress BEFORE UPDATE ON billing_task_wait_release_progress FOR EACH ROW EXECUTE FUNCTION reject_wait_release_progress()`); err != nil {
		t.Fatal(err)
	}
	_, retryErr := worker.ProcessNext(ctx)
	if _, err := f.db.Exec(`DROP TRIGGER reject_wait_release_progress ON billing_task_wait_release_progress; DROP FUNCTION reject_wait_release_progress()`); err != nil {
		t.Fatal(err)
	}
	if retryErr == nil || !strings.Contains(retryErr.Error(), "SYNTHETIC_WAIT_RELEASE_PROGRESS_FAILURE") || !reflect.DeepEqual(beforeRetry, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("worker missed the available expiry beyond the busy page or failed to roll back its release", retryErr)
	}
	if _, err := f.db.Exec(baseView); err != nil {
		t.Fatal(err)
	}
	releasePeer()
	for range 2 {
		// A restarted worker has only database state to recover from.
		worker := NewTaskNotifications(f.transactions).WithTaskWaitReleaseSweep(time.Minute)
		if _, err := worker.ProcessNext(ctx); err != nil {
			t.Fatal("worker failed to retry committed expiry", err)
		}
	}
	var releaseCompleted bool
	if err := f.db.QueryRow(`SELECT completed_at IS NOT NULL FROM billing_task_wait_release_progress WHERE expiry_event_id=$1`, event).Scan(&releaseCompleted); err != nil || releaseCompleted {
		t.Fatal("worker marked both lines released while the keyframe submission was still unknown", releaseCompleted, err)
	}
	var closures int
	var charged, released, maximum int64
	if err := f.db.QueryRow(`SELECT count(*) FILTER (WHERE kind='close'),COALESCE(sum(charged),0),COALESCE(sum(released),0),$3::bigint
 FROM billing_settlement_actions WHERE workspace_id=$1 AND unit_id=$2`, wid, budget.BaseUnitID, line.MaxCredits).Scan(&closures, &charged, &released, &maximum); err != nil || closures != 1 || charged != original.Charged || released != maximum-original.Charged || released <= 0 {
		t.Fatal("expiry changed consumed authority or released unused credits twice", closures, charged, released, maximum, err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		lines, err := readTaskWaitRemaindersTx(ctx, tx, wid, event)
		if err != nil {
			return err
		}
		if len(lines) != 1 || lines[0].Key != line.Key || lines[0].ReleasedCredits != released || lines[0].PreviousQuantity != completedQuantity || lines[0].RemainingQuantity != releasedQuantity {
			t.Fatalf("recovery priced more than the exact released remainder: %+v", lines)
		}
		facts, err := workflowstore.New(tx).LockExecutionOutcome(ctx, wid, graph.RootJobID)
		if err != nil {
			return err
		}
		source, err := workflow.FreezeTaskWaitRecoverySource(facts, facts.Graph.CurrentCycle)
		if err != nil {
			return err
		}
		// Exercise the demand check against a failed frontier that includes the
		// earlier paid clip, as can happen when an ordinary retry cannot reuse it.
		for i := range source.Nodes {
			if source.Nodes[i].ResultID == original.Fact.ProofID {
				source.Nodes[i].State, source.Nodes[i].Checkpoint = "failed", nil
			}
		}
		if _, _, err := taskWaitRecoveryDemandTx(ctx, tx, *facts.Graph, source, lines); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("previously metered shot became eligible for a second paid demand: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	beforeQuote := marketingRepairFinancialSnapshot(t, f)
	createQuote := func() (billing.Quote, error) {
		return f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, event, "1", "", "recover-original-remainder")
	}
	quote, err := createQuote()
	if err != nil || quote.MaxCredits != original.Charged || quote.MaxCredits >= released || quote.Status != "open" {
		t.Fatal("recovery draft must quote only the one unfinished shot inside the released remainder", quote, err)
	}
	var rawCarry, rawSource []byte
	if err := f.db.QueryRow(`SELECT quote_snapshot->'lines'->0->'taskWaitCarry',scope->'source'
 FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, wid, "quote:"+quote.ID).Scan(&rawCarry, &rawSource); err != nil {
		t.Fatal(err)
	}
	var carry struct {
		Quantity       string
		LogicalUnitIDs []string
	}
	if err := json.Unmarshal(rawCarry, &carry); err != nil || carry.Quantity != completedQuantity || !reflect.DeepEqual(carry.LogicalUnitIDs, []string{original.Fact.LogicalUnitID}) {
		t.Fatalf("quote lost the original metered quantity and logical unit: %+v, %v", carry, err)
	}
	var source struct {
		RunID, RootJobID, RootResultID, GraphID, PlanDigest, CommandDigest string
		Cycle                                                              int64
		Nodes                                                              []struct {
			Key, JobID, ResultID, State string
			Checkpoint                  *workflow.DAGCheckpoint
		}
	}
	if err := json.Unmarshal(rawSource, &source); err != nil || source.RunID != graph.Scope.RunID || source.RootJobID != graph.RootJobID ||
		source.RootResultID != graph.RootResultID || source.GraphID != graph.ID || source.PlanDigest != graph.PlanDigest || source.CommandDigest != graph.Scope.CommandDigest || source.Cycle != 1 || len(source.Nodes) != 3 {
		t.Fatalf("quote did not freeze the exact original execution: %+v, %v", source, err)
	}
	var expectedResult, expectedOutput string
	var completedKey string
	if err := f.db.QueryRow(`SELECT c.result_id::text,c.output_digest,n.node_key FROM workflow_dag_checkpoints c
 JOIN workflow_dag_cycle_nodes n ON n.workspace_id=c.workspace_id AND n.job_id=c.job_id WHERE n.graph_id=$1`, graph.ID).Scan(&expectedResult, &expectedOutput, &completedKey); err != nil {
		t.Fatal(err)
	}
	completed, unfinished := source.Nodes[1], source.Nodes[2]
	itemKey := "shot-b"
	if completed.Key != completedKey {
		completed, unfinished = unfinished, completed
		itemKey = "shot-a"
	}
	if completed.Key != completedKey || completed.State != "succeeded" || completed.ResultID != expectedResult || completed.Checkpoint == nil || completed.Checkpoint.OutputDigest != expectedOutput ||
		unfinished.State != "failed" || unfinished.Checkpoint != nil || source.Nodes[0].Key != "compose" || source.Nodes[0].State != "dependency_failed" {
		t.Fatalf("quote did not distinguish the proven frame from the unfinished render: %+v", source.Nodes)
	}
	var demandLine, demandQuantity, demandNode, demandItem string
	if err := f.db.QueryRow(`SELECT scope->'demand'->>'lineKey',scope->'demand'->>'quantity',scope->'demand'->'nodes'->0->>'nodeKey',scope->'demand'->'nodes'->0->>'itemKey'
 FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, wid, "quote:"+quote.ID).Scan(&demandLine, &demandQuantity, &demandNode, &demandItem); err != nil ||
		demandLine != line.Key || demandQuantity != completedQuantity || demandNode != unfinished.Key || demandItem != itemKey {
		t.Fatalf("recovery quote did not identify the exact unfinished billable shot: %s, %s, %s, %s, %v", demandLine, demandQuantity, demandNode, demandItem, err)
	}
	if replay, err := createQuote(); err != nil || replay != quote {
		t.Fatal("recovery quote replay drifted", replay, err)
	}
	if err := f.service.billing.ConfirmQuote(ctx, f.session, wid, quote.ID); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("generic confirmation activated a recovery quote without remaining execution", err)
	}
	if err := f.service.billing.Reserve(ctx, f.session, wid, "quote:"+quote.ID, quote.MaxCredits); err == nil {
		t.Fatal("legacy reserve activated a recovery quote without remaining execution")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		binding, err := f.service.billing.QuoteContextTx(ctx, store, wid, quote.ID)
		if err != nil {
			return err
		}
		_, err = f.service.billing.ConfirmTaskWaitRecoveryQuoteTx(ctx, store, wid, quote.ID, binding.ConfirmationID, f.now)
		return err
	}); err == nil || !strings.Contains(err.Error(), "BILLING_RECOVERY_EXECUTION_REQUIRED") {
		t.Fatal("recovery billing primitive committed without its exact command", err)
	}
	if afterQuote := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(beforeQuote, afterQuote) {
		t.Fatal("preparing or checking a recovery quote changed funding")
	}
	if _, err := f.db.Exec(`INSERT INTO creation_task_outcome_events(id,workspace_id,video_task_id,scope_id,cycle,revision,previous_status,status,recorded_at,resume_expiry_event_id)
 SELECT $1,workspace_id,video_task_id,scope_id,0,revision+1,status,'queued',clock_timestamp(),id FROM creation_task_outcome_events WHERE id=$2`, kernel.NewID(), event); err == nil || !strings.Contains(err.Error(), "CREATION_SCOPED_WAIT_RETURN_SOURCE_INVALID") {
		t.Fatal("scoped resume event could claim an expiry without the command and projection", err)
	}
	competing, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, event, "1", "", "later-remainder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, quote.ID, "old-approval"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("superseded recovery draft could spend: %v", err)
	}
	confirm := func() (workflow.TaskWaitRecoveryReceipt, error) {
		return f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, competing.ID, "approve-remainder")
	}
	beforeConfirm := marketingRepairFinancialSnapshot(t, f)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_wait_recovery_outbox() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF NEW.kind='run_ready' THEN RAISE EXCEPTION 'SYNTHETIC_WAIT_RECOVERY_OUTBOX_FAILURE'; END IF; RETURN NEW; END $$;
 CREATE TRIGGER reject_wait_recovery_outbox BEFORE INSERT ON workflow_outbox FOR EACH ROW EXECUTE FUNCTION reject_wait_recovery_outbox()`); err != nil {
		t.Fatal(err)
	}
	_, confirmErr := confirm()
	if _, err := f.db.Exec(`DROP TRIGGER reject_wait_recovery_outbox ON workflow_outbox; DROP FUNCTION reject_wait_recovery_outbox()`); err != nil {
		t.Fatal(err)
	}
	if confirmErr == nil || !strings.Contains(confirmErr.Error(), "SYNTHETIC_WAIT_RECOVERY_OUTBOX_FAILURE") || !reflect.DeepEqual(beforeConfirm, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("failed recovery outbox did not roll back the new funding", confirmErr)
	}
	receipt, err := confirm()
	if err != nil || receipt.TaskID != task || receipt.ExpiryEventID != event || receipt.RunID == graph.Scope.RunID || receipt.UnitID == budget.BaseUnitID {
		t.Fatal("confirmed recovery did not retain the task and establish independent funding and execution", receipt, err)
	}
	if again, err := confirm(); err != nil || again != receipt {
		t.Fatal("exact confirmation did not replay", again, err)
	}
	if again, err := f.service.CreateTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, event, "1", "", "later-remainder"); err != nil || again.ID != competing.ID || again.Status != "confirmed" {
		t.Fatal("previous draft request did not replay after confirmation", again, err)
	}
	if _, err := f.service.ConfirmTaskWaitRecoveryQuote(ctx, f.session, wid, f.project, task, competing.ID, "second-approval"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("a second action confirmed the same expiry", err)
	}
	if err := f.service.billing.ConfirmQuote(ctx, f.session, wid, competing.ID); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("ordinary quote endpoint accepted a recovery receipt", err)
	}
	var sourceStillVisible bool
	if err := f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM billing_task_wait_release_sources WHERE expiry_event_id=$1)`, event).Scan(&sourceStillVisible); err != nil || !sourceStillVisible {
		t.Fatal("the new scope hid the original expiry from future accounting", sourceStillVisible, err)
	}
	if err := release(event); err != nil {
		t.Fatal("the new scope invalidated original release checks", err)
	}
	keyframeCredits, err := strconv.ParseInt(otherLine.MaxCredits, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	balance, err := f.service.billing.GetBalance(ctx, f.session, wid)
	if err != nil || balance.Reserved != keyframeCredits+competing.MaxCredits {
		t.Fatal("recovery did not preserve the outstanding old hold and new reserve independently", balance, err)
	}
	observeFailure(keyframeAttempt, "synthetic-wait-keyframe-failed")
	if _, err := f.db.Exec(`UPDATE billing_task_wait_release_progress SET next_attempt_at=clock_timestamp() WHERE expiry_event_id=$1`, event); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.ProcessNext(ctx); err != nil {
		t.Fatal("post-recovery release sweep could not process the original line", err)
	}
	if err := f.db.QueryRow(`SELECT completed_at IS NOT NULL FROM billing_task_wait_release_progress WHERE expiry_event_id=$1`, event).Scan(&releaseCompleted); err != nil || !releaseCompleted {
		t.Fatal("independent old release did not complete after the late terminal observation", releaseCompleted, err)
	}
	var tasks, attempts, receipts int
	var currentScope, currentStatus, rootKind string
	var reserved int64
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks WHERE workspace_id=$1),
 (SELECT count(*) FROM ai_attempts WHERE workspace_id=$1 AND run_id=$3),
 (SELECT count(*) FROM workflow_task_wait_recovery_commands WHERE workspace_id=$1 AND expiry_event_id=$4),
 t.execution_scope_id::text,t.status,j.kind,b.reserved FROM creation_video_tasks t
 JOIN workflow_jobs j ON j.workspace_id=t.workspace_id AND j.id=t.execution_scope_id
 JOIN billing_wallets b ON b.workspace_id=t.workspace_id WHERE t.workspace_id=$1 AND t.id=$2`, wid, task, receipt.RunID, event).
		Scan(&tasks, &attempts, &receipts, &currentScope, &currentStatus, &rootKind, &reserved); err != nil ||
		tasks != 1 || attempts != 0 || receipts != 1 || currentScope != receipt.RootJobID || currentStatus != "queued" || rootKind != "wait_recovery" || reserved != competing.MaxCredits {
		t.Fatal("recovery command changed task identity, funding or dispatch", tasks, attempts, receipts, currentScope, currentStatus, rootKind, reserved, err)
	}
	if outcome := reconcileTask(t, f, task, TaskOutcomeTrigger{}); outcome.Status != "queued" || outcome.ScopeID != receipt.RootJobID {
		t.Fatal("outcome sweep lost the dedicated command", outcome)
	}
	leases := workflowstore.NewLeases(f.transactions)
	if _, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Minute); err != nil || found {
		t.Fatal("ordinary stage route could claim the recovery command", found, err)
	}
	job, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryKind}}, time.Minute)
	if err != nil || !found || job.JobID != receipt.RootJobID {
		t.Fatal("dedicated route could not retrieve the exact recovery command", job, found, err)
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		cmd, err := workflow.ExecutionCommandTx(ctx, workflowstore.New(tx), job)
		if err != nil {
			return err
		}
		if cmd.WaitRecovery == nil || cmd.WaitRecovery.TaskWaitRecoveryReceipt != receipt {
			t.Fatal("leased recovery input did not preserve the confirmed identity", cmd.WaitRecovery)
		}
		var frozen taskWaitRecoveryQuoteScope
		if err := json.Unmarshal(cmd.WaitRecovery.QuoteScope, &frozen); err != nil || frozen.Source.RootJobID != graph.RootJobID || frozen.Demand.Nodes[0].NodeKey != unfinished.Key {
			t.Fatal("leased recovery input did not retain the original source and demand", frozen, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var recovered workflow.DAG
	result := workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), result, func(context.Context, workflow.JobResult) error { return nil })
		return err
	}); err == nil || !strings.Contains(err.Error(), "WORKFLOW_TASK_WAIT_RECOVERY_GRAPH_REQUIRED") {
		t.Fatal("recovery root could succeed without its exact graph", err)
	}
	install := func() error {
		return workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
			store := workflowstore.New(tx)
			_, err := workflow.CompleteJobTx(ctx, store, job.Proof(), result, func(ctx context.Context, result workflow.JobResult) error {
				var err error
				recovered, err = workflow.InstallTaskWaitRecoveryDAGTx(ctx, store, result)
				return err
			})
			return err
		})
	}
	if _, err := f.db.Exec(`CREATE FUNCTION alter_recovery_video_spec() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN NEW.spec_digest=repeat('9',64); RETURN NEW; END $$;
 CREATE TRIGGER alter_recovery_video_spec BEFORE INSERT ON workflow_dag_nodes FOR EACH ROW
  WHEN (NEW.kind='wait_recovery_video') EXECUTE FUNCTION alter_recovery_video_spec()`); err != nil {
		t.Fatal(err)
	}
	if err := install(); err == nil || !strings.Contains(err.Error(), "WORKFLOW_TASK_WAIT_RECOVERY_PLAN_INVALID") {
		t.Fatal("planned recovery accepted a node with a different execution spec", err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER alter_recovery_video_spec ON workflow_dag_nodes; DROP FUNCTION alter_recovery_video_spec()`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION alter_recovery_plan_digest() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN NEW.plan_digest=repeat('9',64); RETURN NEW; END $$;
 CREATE TRIGGER alter_recovery_plan_digest BEFORE INSERT ON workflow_dags FOR EACH ROW EXECUTE FUNCTION alter_recovery_plan_digest()`); err != nil {
		t.Fatal(err)
	}
	if err := install(); err == nil || !strings.Contains(err.Error(), "WORKFLOW_TASK_WAIT_RECOVERY_PLAN_INVALID") {
		t.Fatal("planned recovery accepted an incorrect plan digest", err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER alter_recovery_plan_digest ON workflow_dags; DROP FUNCTION alter_recovery_plan_digest()`); err != nil {
		t.Fatal(err)
	}
	if err := install(); err != nil {
		t.Fatal("funded command did not install its approved remainder DAG", err)
	}
	if recovered.Scope.TaskID != task || recovered.Scope.RunID != receipt.RunID || recovered.Scope.UnitID != receipt.UnitID || recovered.NodeCount != 2 || recovered.EdgeCount != 1 {
		t.Fatal("recovery graph did not preserve the exact boundary", recovered)
	}
	if outcome := reconcileTask(t, f, task, TaskOutcomeTrigger{}); outcome.Status != "running" || outcome.ScopeID != receipt.RootJobID || outcome.Cycle != 1 {
		t.Fatal("outcome sweep did not advance the same task onto the new graph", outcome)
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		current, err := store.ReadDAG(ctx, wid, recovered.ID)
		if err != nil {
			return err
		}
		plan, err := store.ReadDAGPlan(ctx, wid, current.ID)
		if err != nil {
			return err
		}
		if current.Scope != recovered.Scope || len(plan.Nodes) != 2 || plan.Nodes[0].Key != "compose" || plan.Nodes[0].Kind != workflow.TaskWaitRecoveryCompose ||
			!reflect.DeepEqual(plan.Nodes[0].Parents, []string{unfinished.Key}) || plan.Nodes[1].Key != unfinished.Key || plan.Nodes[1].Kind != workflow.TaskWaitRecoveryVideo {
			t.Fatal("recovery graph could re-run a completed shot or lose its unfinished prerequisite", current.Scope, plan)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute); err != nil || found {
		t.Fatal("ordinary video route could claim funded recovery work", found, err)
	}
	child, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryVideo}}, time.Minute)
	if err != nil || !found || child.RunID != receipt.RunID {
		t.Fatal("recovery route cannot claim the approved node on the new reserve", child, found, err)
	}
	loaded, err := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now).Load(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	cmd := loaded.Command
	if cmd.WaitRecovery == nil || cmd.WaitRecovery.TaskWaitRecoveryReceipt != receipt || cmd.Node == nil || cmd.Node.Key != unfinished.Key || cmd.GraphID != recovered.ID {
		t.Fatal("leased child lost the scope or the exact unfinished node", cmd.Node, cmd.GraphID)
	}
	terms, err := cmd.WaitRecovery.Terms()
	if err != nil || !slices.ContainsFunc(terms.Source.Nodes, func(node workflow.TaskWaitRecoveryNode) bool {
		return node.Key == completed.Key && node.JobID == completed.JobID && node.ResultID == expectedResult && node.Checkpoint != nil && node.Checkpoint.OutputDigest == expectedOutput
	}) {
		t.Fatal("leased child lost the original completed node proof", err)
	}
	doc, err := m1FrozenDocument(cmd.Storyboard)
	if err != nil || doc.Digest != terms.Source.CommandDigest || doc.Revision != terms.Source.CommandRevision {
		t.Fatal("leased child did not receive the exact original storyboard", err)
	}
	reservedSnapshot := marketingRepairFinancialSnapshot(t, f)
	for _, settle := range []func(context.Context, identity.Session, string, string, int64) error{f.service.billing.Settle, f.service.billing.Release} {
		if err := settle(ctx, f.session, wid, "quote:"+competing.ID, 1); !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("legacy settlement entry point moved the scoped reserve", err)
		}
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SET CONSTRAINTS billing_task_wait_recovery_ledger IMMEDIATE`); err != nil {
			return err
		}
		payments := billingstore.New(tx)
		reservation, found, err := payments.FindReservation(ctx, wid, "quote:"+competing.ID, "generation")
		if err != nil || !found || reservation.UnitID != receipt.UnitID {
			t.Fatal("could not locate the confirmed scoped reservation", err)
		}
		return payments.AppendSettlementLedger(ctx, wid, billing.LedgerWrite{ID: kernel.NewID(), Key: "synthetic unbound recovery ledger action",
			ReservationID: reservation.ID, Event: billing.LedgerEvent{Kind: "generation_settle", ReservedDelta: -1, Amount: 1}, At: f.now()}, nil)
	}); err == nil || !strings.Contains(err.Error(), "BILLING_TASK_WAIT_RECOVERY_ACTION_REQUIRED") {
		t.Fatal("recovery ledger accepted an unassociated charge", err)
	}
	if !reflect.DeepEqual(reservedSnapshot, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("legacy settlement left a partial posting")
	}
	verifyTaskWaitRecoverySettlement(t, f, child, receipt.UnitID, budget, line, competing.MaxCredits, itemKey, completedQuantity)
}

type taskWaitSettlementValidator struct{}

func (taskWaitSettlementValidator) Validate(context.Context, string, string) (filevault.Media, error) {
	return filevault.Media{Kind: "video", ContentType: "video/mp4", Width: 64, Height: 64, DurationSeconds: 3, Streams: 1}, nil
}

func verifyTaskWaitRecoverySettlement(t *testing.T, f admissionFixture, job workflow.LeasedJob, unit string, original billing.MarketingBudget, line billing.QuoteLineSnapshot, credits int64, item, quantity string) {
	t.Helper()
	ctx := context.Background()
	wid := f.wid
	selection := taskWaitLineSelection(t, f, line)
	inputDigest := strings.Repeat("a", 64)
	var attempt ai.Attempt
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		at, err := store.ControlNow(ctx)
		if err != nil {
			return err
		}
		attempt, err = ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: wid, RunID: job.RunID, JobID: job.JobID, UnitID: unit,
			Number: 1, Selection: selection, Metadata: ai.AttemptMetadata{InputDigest: inputDigest}}, at)
		if err != nil {
			return err
		}
		policy := ai.ExecutionBudgetPolicy{Reference: kernel.NewID(), LimitMicros: 100, MaxCalls: 1, AccountSlots: 2,
			Provider: selection.Provider, AccountRef: selection.AccountRef, Region: selection.Region}
		if err := ai.ReserveExecutionTx(ctx, store, policy, ai.ExecutionReservation{WorkspaceID: wid, AttemptID: attempt.ID, Reference: policy.Reference, Micros: 10}); err != nil {
			return err
		}
		if permitted, err := ai.BeginSubmissionTx(ctx, store, wid, attempt.ID, at); err != nil || !permitted {
			t.Fatal("fixture did not record its local submission permit", err)
		}
		return nativeVideoHistorySuccess(ctx, store, attempt, "synthetic-recovery-video-succeeded", ai.NativeUsage{VideoCount: 1, VideoSeconds: 3, ResolutionTier: 720})
	}); err != nil {
		t.Fatal(err)
	}
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := filevault.ValidateGenerated(ctx, objects, taskWaitSettlementValidator{}, filevault.GeneratedIdentity{
		WorkspaceID: wid, CreatorID: f.session.UserID, FileID: kernel.NewID(), VersionID: kernel.NewID()}, bytes.NewBufferString("synthetic recovery clip for settlement"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := file.Record()
	if err != nil {
		t.Fatal(err)
	}
	output := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: wid, ProjectID: f.project, TaskID: job.VideoTaskID, RequestID: job.RequestID,
		RunID: job.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID, Kind: "video", ItemKey: item, InputDigest: inputDigest,
		Digest: record.SHA256, FileID: record.FileID, FileVersionID: record.VersionID, ByteSize: record.ByteSize, ContentType: record.Media.ContentType,
		Width: record.Media.Width, Height: record.Media.Height, DurationMS: 3000, CreatedAt: f.now()}
	result := workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		jobs := workflowstore.New(tx)
		if _, err := creation.StageOutputTx(ctx, creates, output); err != nil {
			return err
		}
		_, err := workflow.CompleteJobTx(ctx, jobs, job.Proof(), result, func(ctx context.Context, r workflow.JobResult) error {
			if _, err := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file); err != nil {
				return err
			}
			if err := creation.PublishStageOutputTx(ctx, creates, output, r.ID); err != nil {
				return err
			}
			return workflow.SaveDAGCheckpointTx(ctx, jobs, r, output.Digest)
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	beforeSettlement := marketingRepairFinancialSnapshot(t, f)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return creationstore.New(tx, creationstore.References{}).ConsumeStageOutput(ctx, output, result.ID)
	}); err == nil || !strings.Contains(err.Error(), "CREATION_TASK_WAIT_RECOVERY_SETTLEMENT_REQUIRED") {
		t.Fatal("recovery output was marked consumed without its exact charge", err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		payments := billingstore.New(tx)
		quote, err := payments.GenerationQuoteID(ctx, wid, unit)
		if err != nil {
			return err
		}
		fake := kernel.NewID()
		_, err = f.service.billing.ApplySettlementTx(ctx, payments, wid, quote, line.Key, fake, fake, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: output.ID, OutputID: output.ID, OutputDigest: output.Digest,
				RepairScopeID: original.ID, Quantity: quantity, ProofID: fake, PolicyVersion: billing.M1SettlementPolicy}, nil
		})
		return err
	}); err == nil || !strings.Contains(err.Error(), "BILLING_TASK_WAIT_RECOVERY_COMPLETION_INVALID") {
		t.Fatal("a forged proof charged the reserved recovery line", err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		payments := billingstore.New(tx)
		quote, err := payments.GenerationQuoteID(ctx, wid, unit)
		if err != nil {
			return err
		}
		reservation, found, err := payments.FindReservation(ctx, wid, "quote:"+quote, "generation")
		if err != nil || !found || reservation.UnitID != unit {
			t.Fatal("could not locate the scoped reservation for completion", err)
		}
		return payments.InsertSettlementAction(ctx, wid, billing.SettlementReceipt{ActionID: result.ID, UnitID: unit, ReservationID: reservation.ID,
			LineKey: line.Key, MeteredQuantity: quantity, CreatedAt: f.now(), Fact: billing.SettlementFact{Kind: "complete", Reason: "initial",
				LogicalUnitID: output.ID, OutputID: output.ID, OutputDigest: output.Digest, RepairScopeID: original.ID, Quantity: quantity,
				ProofID: result.ID, PolicyVersion: billing.M1SettlementPolicy}})
	}); err == nil || !strings.Contains(err.Error(), "BILLING_TASK_WAIT_RECOVERY_CHARGE_INVALID") {
		t.Fatal("the genuine result accepted an incorrect zero-value completion", err)
	}
	if !reflect.DeepEqual(beforeSettlement, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("rejected proof left a partial settlement")
	}
	worker := &m1Generator{transactions: f.transactions, creation: f.creation, assets: f.service.assets,
		cfg: M1GenerationConfig{WorkspaceID: wid, TaskID: job.VideoTaskID, Clock: f.now, DatabaseTimeout: 5 * time.Second}}
	if _, err := f.db.Exec(`CREATE FUNCTION reject_recovery_consumption() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_RECOVERY_CONSUMPTION_FAILURE'; END $$;
 CREATE TRIGGER reject_recovery_consumption BEFORE INSERT ON creation_stage_consumptions FOR EACH ROW EXECUTE FUNCTION reject_recovery_consumption()`); err != nil {
		t.Fatal(err)
	}
	if err := worker.accounting().Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_RECOVERY_CONSUMPTION_FAILURE") {
		t.Fatal("worker completed the recovery charge despite a failed consumption write", err)
	}
	if !reflect.DeepEqual(beforeSettlement, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("consumption failure left a partial charge")
	}
	if _, err := f.db.Exec(`DROP TRIGGER reject_recovery_consumption ON creation_stage_consumptions; DROP FUNCTION reject_recovery_consumption()`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := worker.accounting().Reconcile(ctx); err != nil {
			t.Fatal("recovery output did not settle against its appended funding", err)
		}
	}
	var oldCount, newCount int
	var fromRecovery, fromOriginal int64
	if err := f.db.QueryRow(`SELECT count(*) FILTER (WHERE unit_id=$2 AND line_key=$4),count(*) FILTER (WHERE unit_id=$3 AND id=$5),
 COALESCE(sum(charged) FILTER (WHERE unit_id=$3),0),COALESCE(sum(charged) FILTER (WHERE unit_id=$2 AND line_key=$4),0)
 FROM billing_settlement_actions WHERE workspace_id=$1 AND unit_id IN ($2,$3)`, wid, original.BaseUnitID, unit, line.Key, result.ID).
		Scan(&oldCount, &newCount, &fromRecovery, &fromOriginal); err != nil || oldCount != 2 || newCount != 1 || fromRecovery != credits || fromOriginal != credits {
		t.Fatal("worker spent the wrong funding or repeated a consumed charge", oldCount, newCount, fromRecovery, fromOriginal, err)
	}
}
