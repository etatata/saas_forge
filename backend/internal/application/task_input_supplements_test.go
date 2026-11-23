package application

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestTaskInputSupplementResumesOriginalFirstQuote(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "supplement", "合成运营补件用例", "0")
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{
		LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "supplement",
	})
	if err != nil {
		t.Fatal(err)
	}
	service := NewTaskInputSupplements(f.transactions)
	target := TaskInputTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: task.VideoTaskID}
	action := TaskInputCommand{ActionID: kernel.NewID(), Text: "请补充活动日期"}
	if _, err := service.Request(ctx, axesAdmin(t, f), target, action); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("content review authority granted supplement access: %v", err)
	}
	admin := provisionTestAdmin(t, f, "supplement-reviewer@example.test", "task_input.manage")
	requirement, err := service.Request(ctx, admin, target, action)
	if err != nil {
		t.Fatal(err)
	}
	assertSubmitAction := func(session identity.Session, want bool) {
		t.Helper()
		status, err := f.service.ReadMarketingTaskStatus(ctx, session, f.wid, f.project, target.TaskID)
		if err != nil || slices.Contains(status.AllowedActions, "submit_input") != want {
			t.Fatalf("status supplement availability = %v, want %v, %v", status.AllowedActions, want, err)
		}
	}
	assertSubmitAction(f.session, true)
	if replay, err := service.Request(ctx, admin, target, action); err != nil || replay.ID != requirement.ID || replay.ExpiresAt == nil ||
		requirement.ExpiresAt == nil || !replay.ExpiresAt.Equal(*requirement.ExpiresAt) {
		t.Fatalf("request replay = %+v, %v", replay, err)
	}
	uid := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at)
 SELECT $1,'another-input-member@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'owner')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	other, _, err := f.auth.Login(ctx, identity.Merchant, "another-input-member@example.test", "input-admission-fixture-only", "", "input-supplement")
	if err != nil {
		t.Fatal(err)
	}
	if list, err := service.MerchantList(ctx, other, f.wid, f.project); err != nil || len(list) != 0 {
		t.Fatalf("another workspace member received private supplement records: %v", err)
	}
	assertSubmitAction(other, false)
	if _, err := service.Submit(ctx, other, target, TaskInputCommand{ActionID: kernel.NewID(),
		RequestID: requirement.ID, Revision: 1, Text: "其他账号不可补件",
	}); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("another workspace member submitted a supplement: %v", err)
	}

	submission, err := service.Submit(ctx, f.session, target, TaskInputCommand{
		ActionID: kernel.NewID(), RequestID: requirement.ID, Revision: 1, Text: "活动日期 12 月 18 日",
	})
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := service.Submit(ctx, f.session, target, TaskInputCommand{
		ActionID: kernel.NewID(), RequestID: requirement.ID, SubmissionID: submission.ID, Revision: 1, Text: "活动日期 12 月 19 日",
	})
	if err != nil {
		t.Fatal(err)
	}
	review := TaskInputCommand{ActionID: kernel.NewID(), RequestID: requirement.ID, SubmissionID: submission.ID, Revision: 1, Decision: "approved"}
	if _, err := service.Review(ctx, admin, target, review); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("superseded submission could be approved: %v", err)
	}
	// Ensure an error after the approval action cannot leave the quote reopened.
	if _, err := f.db.Exec(`CREATE FUNCTION reject_supplement_quote_wait() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_SUPPLEMENT_QUOTE_WAIT'; END $$;
 CREATE TRIGGER reject_supplement_quote_wait BEFORE INSERT ON creation_task_waits
 FOR EACH ROW WHEN (NEW.kind='quote') EXECUTE FUNCTION reject_supplement_quote_wait()`); err != nil {
		t.Fatal(err)
	}
	review.SubmissionID = replacement.ID
	if _, err := service.Review(ctx, admin, target, review); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_SUPPLEMENT_QUOTE_WAIT") {
		t.Fatalf("approval did not reach frozen-wait write: %v", err)
	}
	view, err := service.AdminView(ctx, admin, target)
	if err != nil || !view.CanReview || view.Status != "awaiting_input" || view.Review != nil {
		t.Fatalf("failed approval partially changed the task: %+v %v", view, err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER reject_supplement_quote_wait ON creation_task_waits`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Review(ctx, admin, target, review); err != nil {
		t.Fatal(err)
	}
	assertSubmitAction(f.session, false)
	var status, requestID string
	var revision, waits int
	err = f.db.QueryRow(`SELECT t.status,t.request_id::text,t.outcome_revision,
	 (SELECT count(*) FROM creation_task_waits w WHERE w.video_task_id=t.id)
	 FROM creation_video_tasks t WHERE t.id=$1`, target.TaskID).Scan(&status, &requestID, &revision, &waits)
	if err != nil || status != "awaiting_confirmation" || requestID != task.RequestID || revision != 2 || waits != 3 {
		t.Fatalf("wrong recovery: %s %s %d %d %v", status, requestID, revision, waits, err)
	}
}

func checkTaskInputSupplementQuote(t *testing.T, f admissionFixture) {
	t.Helper()
	ctx := context.Background()
	draft := f.save(t, "supplement-quote", "合成运营补件重新报价", "0")
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{
		LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "supplement-first-quote",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewTaskInputSupplements(f.transactions)
	target := TaskInputTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: task.VideoTaskID}
	admin := provisionTestAdmin(t, f, "supplement-quote@example.test", "task_input.manage")
	summary := func() (MarketingQuoteSummary, error) {
		return f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, target.TaskID)
	}
	first, err := summary()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(digest, key string) (MarketingTotalQuote, error) {
		return f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, target.TaskID, digest, key)
	}
	old, err := quote(first.Digest, "supplement-before")
	if err != nil {
		t.Fatal(err)
	}
	confirm := func(id, key string) error {
		return f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, target.TaskID, id, key)
	}
	requirement, err := svc.Request(ctx, admin, target, TaskInputCommand{ActionID: kernel.NewID(), Text: "请核对活动日期"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := svc.MerchantList(ctx, f.session, f.wid, f.project)
	if err != nil || len(before) != 1 || before[0].Request.ID != requirement.ID || !before[0].CanSubmit || before[0].ExpiresAt == nil {
		t.Fatalf("supplement was not discoverable: %+v %v", before, err)
	}
	in := TaskInputCommand{ActionID: kernel.NewID(), RequestID: requirement.ID, Revision: 1, Text: "12 月 19 日"}
	sub, err := svc.Submit(ctx, f.session, target, in)
	if err != nil {
		t.Fatal(err)
	}
	after, err := svc.MerchantList(ctx, f.session, f.wid, f.project)
	if err != nil || len(after) != 1 || after[0].ExpiresAt == nil || !after[0].ExpiresAt.Equal(*before[0].ExpiresAt) {
		t.Fatalf("submission extended the deadline: %+v %v", after, err)
	}
	if _, err := summary(); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("new quote review allowed before approval: %v", err)
	}
	if _, err := quote(first.Digest, "supplement-quote-while-pending"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("new quote allowed before approval: %v", err)
	}
	if err := confirm(old.QuoteID, "supplement-confirm-while-pending"); !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("old quote confirmed before approval: %v", err)
	}
	if _, err := quote(first.Digest, "supplement-before"); !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("obsolete open quote was replayed: %v", err)
	}

	review := TaskInputCommand{ActionID: kernel.NewID(), RequestID: requirement.ID, SubmissionID: sub.ID, Revision: 1, Decision: "returned", Text: "请补上年份"}
	if _, err := svc.Review(ctx, admin, target, review); err != nil {
		t.Fatal(err)
	}
	review.ActionID, review.Decision, review.Text = kernel.NewID(), "approved", ""
	if _, err := svc.Review(ctx, admin, target, review); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("returned version approved: %v", err)
	}
	in.ActionID, in.SubmissionID, in.Text = kernel.NewID(), sub.ID, "2026 年 12 月 19 日"
	sub, err = svc.Submit(ctx, f.session, target, in)
	if err != nil {
		t.Fatal(err)
	}
	review.SubmissionID = sub.ID
	if _, err := svc.Review(ctx, admin, target, review); err != nil {
		t.Fatal(err)
	}
	updated, err := summary()
	if err != nil || updated.Digest == first.Digest || updated.VideoTaskID != target.TaskID {
		t.Fatalf("original task did not get a fresh quote review: %+v %v", updated, err)
	}
	if err := confirm(old.QuoteID, "supplement-confirm-stale"); !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("old quote valid after approval: %v", err)
	}
	newQuote, err := quote(updated.Digest, "supplement-after")
	if err != nil || newQuote.QuoteID == old.QuoteID {
		t.Fatalf("fresh quote missing: %+v %v", newQuote, err)
	}
	if err := confirm(newQuote.QuoteID, "supplement-fresh-confirm"); err != nil {
		t.Fatal(err)
	}
	if err := confirm(newQuote.QuoteID, "supplement-fresh-confirm"); err != nil {
		t.Fatalf("committed confirmation replay failed: %v", err)
	}
	if _, err := quote(first.Digest, "supplement-before"); !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("confirming the new quote reactivated replay of the old quote: %v", err)
	}
	view, err := svc.AdminView(ctx, admin, target)
	if err != nil || view.CanRequest {
		t.Fatalf("task could ask for input after confirmation: %+v %v", view, err)
	}
	if _, err := svc.Request(ctx, admin, target, TaskInputCommand{ActionID: kernel.NewID(), Revision: view.Revision, Text: "不能再补件"}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("request after confirmation was allowed: %v", err)
	}
	var runs, reservations int
	err = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs WHERE video_task_id=$1),
	 (SELECT count(*) FROM billing_reservations r JOIN billing_units u ON u.id=r.billing_unit_id WHERE u.scope#>>'{summary,videoTaskId}'=$1::text)`, target.TaskID).Scan(&runs, &reservations)
	if err != nil || runs != 1 || reservations != 1 {
		t.Fatalf("confirmation effects = %d runs, %d reservations, %v", runs, reservations, err)
	}
}

func TestExpiredTaskInputReturnsToSupplementWaitOnMerchantSubmission(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "expired-input", "合成补件到期用例", "0")
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{
		LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "expired-input",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewTaskInputSupplements(f.transactions)
	target := TaskInputTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: task.VideoTaskID}
	admin := provisionTestAdmin(t, f, "expired-input@example.test", "task_input.manage")
	req, err := svc.Request(ctx, admin, target, TaskInputCommand{ActionID: kernel.NewID(), Text: "请补活动时间"})
	if err != nil {
		t.Fatal(err)
	}
	in := TaskInputCommand{ActionID: kernel.NewID(), RequestID: req.ID, Revision: 1, Text: "本周五"}
	sub, err := svc.Submit(ctx, f.session, target, in)
	if err != nil {
		t.Fatal(err)
	}
	var waitID string
	var deadline time.Time
	if err := f.db.QueryRow(`SELECT id::text,expires_at FROM creation_task_waits WHERE video_task_id=$1 AND kind='input'`, task.VideoTaskID).Scan(&waitID, &deadline); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return creation.ExpireTaskWaitTx(ctx, waitTestClock{creationstore.New(tx, creationstore.References{}), deadline}, f.wid, waitID)
	}); err != nil {
		t.Fatal(err)
	}
	review := TaskInputCommand{ActionID: kernel.NewID(), RequestID: req.ID, SubmissionID: sub.ID, Revision: 2, Decision: "approved"}
	if _, err := svc.Review(ctx, admin, target, review); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("expired supplement could be approved: %v", err)
	}
	in.Revision, in.ActionID, in.SubmissionID, in.Text = 2, kernel.NewID(), sub.ID, "本周五 14:00"
	returned, err := svc.Submit(ctx, f.session, target, in)
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.AdminView(ctx, admin, target)
	if err != nil || view.Revision != 3 || view.Status != "awaiting_input" || !view.CanReview || view.Submission == nil || view.Submission.ID != returned.ID {
		t.Fatalf("return did not restore input wait: %+v %v", view, err)
	}
	review.Revision, review.SubmissionID = 3, returned.ID
	if _, err := svc.Review(ctx, admin, target, review); err != nil {
		t.Fatal(err)
	}
	view, err = svc.AdminView(ctx, admin, target)
	if err != nil || view.Revision != 4 || view.Status != "awaiting_confirmation" || !view.CanRequest {
		t.Fatalf("review did not restore original quote wait: %+v %v", view, err)
	}
}

func TestSupplementRequestOpensFirstTrackedWaitForAnEarlierAdmission(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "legacy-supplement", "合成历史受理补件", "0")
	task, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{
		LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "legacy-supplement",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewTaskInputSupplements(f.transactions)
	target := TaskInputTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: task.VideoTaskID}
	admin := provisionTestAdmin(t, f, "legacy-supplement@example.test", "task_input.manage")
	view, err := svc.AdminView(ctx, admin, target)
	if err != nil || !view.CanRequest || view.ExpiresAt != nil {
		t.Fatalf("unstarted task without historic wait could not request input: %+v %v", view, err)
	}
	action, err := svc.Request(ctx, admin, target, TaskInputCommand{ActionID: kernel.NewID(), Text: "请补活动时间"})
	if err != nil || action.ExpiresAt == nil {
		t.Fatalf("supplement did not freeze a new wait: %+v %v", action, err)
	}
	var status, kind string
	var revision, waits int
	err = f.db.QueryRow(`SELECT t.status,w.kind,t.outcome_revision,
 (SELECT count(*) FROM creation_task_waits WHERE video_task_id=t.id)
 FROM creation_video_tasks t JOIN creation_task_waits w ON w.video_task_id=t.id WHERE t.id=$1`, target.TaskID).Scan(&status, &kind, &revision, &waits)
	if err != nil || status != "awaiting_input" || kind != "input" || revision != 1 || waits != 1 {
		t.Fatalf("legacy request produced incorrect wait history: %s %s %d %d %v", status, kind, revision, waits, err)
	}
}

func TestSupplementAdminWriteDoesNotWaitForMerchantIdentityLock(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "supplement-merchant-lock", "合成补件锁序", "0")
	task, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{
		LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "supplement-merchant-lock",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewTaskInputSupplements(f.transactions)
	target := TaskInputTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: task.VideoTaskID}
	admin := provisionTestAdmin(t, f, "supplement-merchant-lock@example.test", "task_input.manage")
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		// The merchant's authorization holds its account lock before attempting
		// to acquire the project lock. Ops must not wait on that account under
		// the project lock, including during PostgreSQL constraint checks.
		deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_, err := svc.Request(deadline, admin, target, TaskInputCommand{ActionID: kernel.NewID(), Text: "请补活动时间"})
		if err != nil {
			return err
		}
		_, err = creationstore.New(tx, creationstore.References{}).LockProject(ctx, f.wid, f.project)
		return err
	}); err != nil {
		t.Fatalf("admin supplement waited for the merchant identity lock: %v", err)
	}
}
