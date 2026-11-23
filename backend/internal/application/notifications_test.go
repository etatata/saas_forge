package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// Source facts come from a real admitted/confirmed task and a fenced local
// failure. No vendor attempt or final media success is invented by this helper.
func failedNotificationFixture(t *testing.T) (admissionFixture, creation.TaskOutcome, string) {
	t.Helper()
	f, q, a, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "notification-fixture-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "notification-fixture-confirm"); err != nil {
		t.Fatal(err)
	}
	job, found, err := workflowstore.NewLeases(f.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if _, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"}); err != nil {
		t.Fatal(err)
	}
	outcome := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{})
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3`, f.wid, a.VideoTaskID, outcome.Revision).Scan(&event); err != nil {
		t.Fatal(err)
	}
	return f, outcome, event
}

func TestNotificationDeliveryPersistsOriginalSourceAndReadReceipt(t *testing.T) {
	f, outcome, event := failedNotificationFixture(t)
	ctx := context.Background()
	delivery := NewTaskNotifications(f.transactions)
	first, err := delivery.Deliver(ctx, f.wid, event)
	if err != nil || first.Outcome != "delivered" || first.Source.TaskID != outcome.TaskID || first.Source.RecipientID != f.session.UserID || first.Source.Kind != "failed" {
		t.Fatal(first, err)
	}
	replay, err := delivery.Deliver(ctx, f.wid, event)
	if err != nil || replay != first {
		t.Fatal("event replay changed original receipt", replay, err)
	}
	inbox, err := opsstore.NewNotifications(f.transactions)
	if err != nil {
		t.Fatal(err)
	}
	page, err := inbox.List(ctx, f.session, f.wid, "", 20)
	if err != nil || len(page.Items) != 1 || page.Items[0].Receipt != first || page.Items[0].ReadAt != nil {
		t.Fatal(page, err)
	}
	read, err := inbox.MarkRead(ctx, f.session, f.wid, first.ID)
	if err != nil || read.IsZero() {
		t.Fatal(read, err)
	}
	again, err := inbox.MarkRead(ctx, f.session, f.wid, first.ID)
	if err != nil || again != read {
		t.Fatal("read receipt changed", again, err)
	}
	var receipts, reads, tasks, attempts int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_notification_receipts),(SELECT count(*) FROM ops_notification_reads),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM ai_attempts)`).Scan(&receipts, &reads, &tasks, &attempts); err != nil || receipts != 1 || reads != 1 || tasks != 1 || attempts != 0 {
		t.Fatal(receipts, reads, tasks, attempts, err)
	}
	removeNotificationCreator(t, f)
	if _, err := inbox.List(ctx, f.session, f.wid, "", 20); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("removed member read inbox", err)
	}
	if _, err := inbox.MarkRead(ctx, f.session, f.wid, first.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("removed member replayed read", err)
	}
}

func TestNotificationSourceRejectsWrongWorkspaceAndForgedRecipient(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx := context.Background()
	delivery := NewTaskNotifications(f.transactions)
	if _, err := delivery.Deliver(ctx, kernel.NewID(), event); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("wrong workspace source accepted", err)
	}
	if _, err := delivery.Deliver(ctx, f.wid, kernel.NewID()); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("unknown event accepted", err)
	}
	first, err := delivery.Deliver(ctx, f.wid, event)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"ops_notification_receipts", "ops_notification_reads"} {
		if table == "ops_notification_reads" {
			inbox, _ := opsstore.NewNotifications(f.transactions)
			if _, err := inbox.MarkRead(ctx, f.session, f.wid, first.ID); err != nil {
				t.Fatal(err)
			}
		}
		field := "recorded_at"
		if table == "ops_notification_reads" {
			field = "read_at"
		}
		for _, query := range []string{"UPDATE " + table + " SET " + field + "=clock_timestamp()", "DELETE FROM " + table, "TRUNCATE " + table + " CASCADE"} {
			if _, err := f.db.Exec(query); err == nil {
				t.Fatal("notification audit mutated", query)
			}
		}
	}
	forged := first
	forged.ID = kernel.NewID()
	peer := notificationPeer(t, f)
	forged.Source.RecipientID = peer.UserID
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error { return opsstore.New(tx).AppendNotificationReceipt(ctx, forged) })
	if err == nil || !strings.Contains(err.Error(), "OPS_NOTIFICATION_SOURCE_MISMATCH") {
		t.Fatal("forged source recipient passed database provenance")
	}
	for _, mutate := range []func(*ops.NotificationReceipt){
		func(r *ops.NotificationReceipt) { r.Source.WorkspaceID = kernel.NewID() },
		func(r *ops.NotificationReceipt) { r.Source.TaskID = kernel.NewID() },
		func(r *ops.NotificationReceipt) { r.Source.ProjectID = kernel.NewID() },
		func(r *ops.NotificationReceipt) { r.Source.ScopeID = kernel.NewID() },
		func(r *ops.NotificationReceipt) { r.Source.Revision++ },
		func(r *ops.NotificationReceipt) { r.Source.Cycle++ },
		func(r *ops.NotificationReceipt) { r.Source.OccurredAt = r.Source.OccurredAt.Add(time.Second) },
		func(r *ops.NotificationReceipt) { r.Source.Kind = "completed" },
		func(r *ops.NotificationReceipt) { r.Outcome = "stale" },
	} {
		forged := first
		forged.ID = kernel.NewID()
		mutate(&forged)
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error { return opsstore.New(tx).AppendNotificationReceipt(ctx, forged) })
		if err == nil || !strings.Contains(err.Error(), "OPS_NOTIFICATION_SOURCE_MISMATCH") {
			t.Fatal("forged notification escaped immutable source verification", err)
		}
	}
	inbox, _ := opsstore.NewNotifications(f.transactions)
	if page, err := inbox.List(ctx, peer, f.wid, "", 20); err != nil || len(page.Items) != 0 {
		t.Fatal("space peer read another recipient inbox", page, err)
	}
	if _, err := inbox.MarkRead(ctx, peer, f.wid, first.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("space peer marked another recipient read", err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_notification_receipts`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func notificationPeer(t *testing.T, f admissionFixture) identity.Session {
	t.Helper()
	uid := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'notification-peer@example.test',password_hash,email_verified_at FROM merchant_users WHERE id=$2`, uid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role)VALUES($1,$2,'member')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	session, _, err := f.auth.Login(context.Background(), identity.Merchant, "notification-peer@example.test", "input-admission-fixture-only", "", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func removeNotificationCreator(t *testing.T, f admissionFixture) {
	t.Helper()
	ctx := context.Background()
	peer := notificationPeer(t, f)
	if err := f.auth.Reauthenticate(ctx, f.session, "input-admission-fixture-only", ""); err != nil {
		t.Fatal(err)
	}
	members, err := f.auth.ListTeamMembers(ctx, f.session, f.wid, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	revision := ""
	for _, m := range members.Items {
		if m.UserID == peer.UserID {
			revision = m.Revision
		}
	}
	if _, err := f.auth.UpdateWorkspaceMember(ctx, f.session, f.wid, peer.UserID, "owner", revision); err != nil {
		t.Fatal(err)
	}
	if err := f.auth.Reauthenticate(ctx, peer, "input-admission-fixture-only", ""); err != nil {
		t.Fatal(err)
	}
	members, err = f.auth.ListTeamMembers(ctx, peer, f.wid, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	revision = ""
	for _, m := range members.Items {
		if m.UserID == f.session.UserID {
			revision = m.Revision
		}
	}
	if err := f.auth.RemoveWorkspaceMember(ctx, peer, f.wid, f.session.UserID, revision); err != nil {
		t.Fatal(err)
	}
}

func failedGraphNotificationFixture(t *testing.T) (admissionFixture, workflow.DAG, string) {
	t.Helper()
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	job := claimCompose(t, f)
	if _, err := workflowstore.NewLeases(f.transactions).Complete(ctx, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
	if out.Status != "failed" {
		t.Fatal(out)
	}
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3`, f.wid, out.TaskID, out.Revision).Scan(&event); err != nil {
		t.Fatal(err)
	}
	return f, g, event
}
func recoverNotificationGraph(t *testing.T, f admissionFixture, g workflow.DAG) {
	t.Helper()
	if _, err := f.dagRecovery().RecoverMerchant(context.Background(), f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: kernel.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
}
func TestNotificationOldCycleRecordsStaleWithoutRewritingDeliveredHistory(t *testing.T) {
	for _, previouslyDelivered := range []bool{false, true} {
		t.Run(map[bool]string{false: "late_first_delivery", true: "original_delivery_replay"}[previouslyDelivered], func(t *testing.T) {
			f, g, event := failedGraphNotificationFixture(t)
			ctx := context.Background()
			service := NewTaskNotifications(f.transactions)
			var first ops.NotificationReceipt
			if previouslyDelivered {
				var err error
				first, err = service.Deliver(ctx, f.wid, event)
				if err != nil {
					t.Fatal(err)
				}
			}
			recoverNotificationGraph(t, f, g)
			var before string
			if err := f.db.QueryRow(`SELECT row_to_json(t)::text FROM creation_video_tasks t WHERE id=$1`, g.Scope.TaskID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			got, err := service.Deliver(ctx, f.wid, event)
			want := "stale"
			if previouslyDelivered {
				want = "delivered"
			}
			if err != nil || got.Outcome != want || (previouslyDelivered && got != first) {
				t.Fatal("old notification changed current outcome", got, err)
			}
			inbox, _ := opsstore.NewNotifications(f.transactions)
			page, err := inbox.List(ctx, f.session, f.wid, "", 20)
			count := 0
			if previouslyDelivered {
				count = 1
			}
			if err != nil || len(page.Items) != count {
				t.Fatal(page, err)
			}
			if !previouslyDelivered {
				if _, err := inbox.MarkRead(ctx, f.session, f.wid, got.ID); !errors.Is(err, kernel.ErrNotFound) {
					t.Fatal("stale receipt became visible", err)
				}
			}
			var after string
			if err := f.db.QueryRow(`SELECT row_to_json(t)::text FROM creation_video_tasks t WHERE id=$1`, g.Scope.TaskID).Scan(&after); err != nil || before != after {
				t.Fatal("notification rewrote task", err)
			}
		})
	}
}
func TestNotificationConcurrentDeliveryAndReadProduceOneOriginalReceipt(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	service := NewTaskNotifications(f.transactions)
	results := make(chan ops.NotificationReceipt, 2)
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { r, err := service.Deliver(ctx, f.wid, event); results <- r; failures <- err }()
	}
	for i := 0; i < 2; i++ {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
	}
	a, b := <-results, <-results
	if a != b {
		t.Fatal("concurrent event delivered twice", a, b)
	}
	inbox, _ := opsstore.NewNotifications(f.transactions)
	reads := make(chan time.Time, 2)
	for i := 0; i < 2; i++ {
		go func() { at, err := inbox.MarkRead(ctx, f.session, f.wid, a.ID); reads <- at; failures <- err }()
	}
	for i := 0; i < 2; i++ {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
	}
	one, two := <-reads, <-reads
	if one != two || one.IsZero() {
		t.Fatal("concurrent read changed first acknowledgement", one, two)
	}
	var count int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_notification_receipts)+(SELECT count(*) FROM ops_notification_reads)`).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
func TestNotificationReceiptAndReadFaultsRemainRecoverable(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx := context.Background()
	service := NewTaskNotifications(f.transactions)
	if _, err := f.db.Exec(`CREATE FUNCTION synthetic_notification_fault()RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'synthetic notification fault';END$$;CREATE TRIGGER synthetic_notification_fault BEFORE INSERT ON ops_notification_receipts FOR EACH ROW EXECUTE FUNCTION synthetic_notification_fault()`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Deliver(ctx, f.wid, event); err == nil {
		t.Fatal("failed notification returned receipt")
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_notification_receipts`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed notification left facts", count, err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER synthetic_notification_fault ON ops_notification_receipts`); err != nil {
		t.Fatal(err)
	}
	receipt, err := service.Deliver(ctx, f.wid, event)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE TRIGGER synthetic_notification_fault BEFORE INSERT ON ops_notification_reads FOR EACH ROW EXECUTE FUNCTION synthetic_notification_fault()`); err != nil {
		t.Fatal(err)
	}
	inbox, _ := opsstore.NewNotifications(f.transactions)
	if _, err := inbox.MarkRead(ctx, f.session, f.wid, receipt.ID); err == nil {
		t.Fatal("failed read returned success")
	}
	page, err := inbox.List(ctx, f.session, f.wid, "", 20)
	if err != nil || len(page.Items) != 1 || page.Items[0].ReadAt != nil || page.Items[0].Receipt != receipt {
		t.Fatal("read fault rewrote delivery", page, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION synthetic_notification_fault() CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := inbox.MarkRead(ctx, f.session, f.wid, receipt.ID); err != nil {
		t.Fatal("read could not recover", err)
	}
}

func waitNotificationBlock(t *testing.T, ctx context.Context, db *sql.DB, pid int) {
	t.Helper()
	for {
		var waiting bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}
func TestNotificationReadRevalidatesSessionAfterAcknowledgementWait(t *testing.T) {
	f, _, event := failedNotificationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	receipt, err := NewTaskNotifications(f.transactions).Deliver(ctx, f.wid, event)
	if err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(f.now().Unix())
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{Key: []byte(strings.Repeat("I", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: func() time.Time { return time.Unix(clock.Load(), 0) }}))
	if err != nil {
		t.Fatal(err)
	}
	txs := identityinfra.Transactions{DB: f.db, Identity: auth}
	inbox, _ := opsstore.NewNotifications(txs)
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `INSERT INTO ops_notification_reads(workspace_id,recipient_id,notification_id,read_at)VALUES($1,$2,$3,clock_timestamp())`, f.wid, f.session.UserID, receipt.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		at, err := inbox.MarkRead(ctx, f.session, f.wid, receipt.ID)
		if err != nil && !at.IsZero() {
			done <- errors.New("failed read exposed acknowledgement")
			return
		}
		done <- err
	}()
	waitNotificationBlock(t, ctx, f.db, pid)
	clock.Add(int64((72 * time.Hour) / time.Second))
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("expired session recovered read after wait", err)
	}
}

// A delivery blocked on its ops key must keep the source head stable. Otherwise
// recovery could commit a new cycle before this delivery claims the old one is
// current; the resulting row would either lie or fail its provenance check.
func TestNotificationDeduplicationWaitKeepsSourceStableAgainstRecovery(t *testing.T) {
	f, g, event := failedGraphNotificationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var blockerPID int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}
	if err := opsstore.New(blocker).LockNotification(ctx, ops.NotificationRequest{WorkspaceID: f.wid, RecipientID: f.session.UserID, SourceKind: "task_outcome", EventID: event}); err != nil {
		t.Fatal(err)
	}
	type deliveryResult struct {
		receipt ops.NotificationReceipt
		err     error
	}
	delivered := make(chan deliveryResult, 1)
	go func() {
		r, err := NewTaskNotifications(f.transactions).Deliver(ctx, f.wid, event)
		delivered <- deliveryResult{r, err}
	}()
	waitNotificationBlock(t, ctx, f.db, blockerPID)
	var deliveryPID int
	if err := f.db.QueryRowContext(ctx, `SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) LIMIT 1`, blockerPID).Scan(&deliveryPID); err != nil {
		t.Fatal(err)
	}
	recovered := make(chan error, 1)
	go func() {
		_, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: kernel.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil })
		recovered <- err
	}()
	waitNotificationBlock(t, ctx, f.db, deliveryPID)
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	first := <-delivered
	if first.err != nil || first.receipt.Outcome != "delivered" || first.receipt.Source.Cycle != 1 {
		t.Fatal("delivery lost its locked original source", first.receipt, first.err)
	}
	if err := <-recovered; err != nil {
		t.Fatal("recovery could not resume after delivery commit", err)
	}
	replay, err := NewTaskNotifications(f.transactions).Deliver(ctx, f.wid, event)
	if err != nil || replay != first.receipt {
		t.Fatal("recovery rewrote delivered history", replay, err)
	}
	var cycle, tasks int
	if err := f.db.QueryRow(`SELECT execution_cycle,(SELECT count(*) FROM creation_video_tasks) FROM creation_video_tasks WHERE id=$1`, g.Scope.TaskID).Scan(&cycle, &tasks); err != nil || cycle != 2 || tasks != 1 {
		t.Fatal("notification changed recovery identity", cycle, tasks, err)
	}
}
