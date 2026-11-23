package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type rejectionHookOwner struct {
	parent       WorkspaceTransactions
	calls        int
	beforeSecond func() error
}

func (o *rejectionHookOwner) WithWorkspaceTx(ctx context.Context, s identity.Session, wid string, fn func(*sql.Tx) error) error {
	o.calls++
	if o.calls == 2 {
		if err := o.beforeSecond(); err != nil {
			return err
		}
	}
	return o.parent.WithWorkspaceTx(ctx, s, wid, fn)
}

func checkConfirmationRejections(t *testing.T, f *admissionFixture, req QuoteRequest) {
	t.Helper()
	ctx := context.Background()
	for range 2 {
		if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "balance-denied"); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("empty wallet confirmed: %v", err)
		}
	}
	var status string
	var rejected int
	if err := f.db.QueryRow(`SELECT t.status,(SELECT count(*) FROM creation_task_events e WHERE e.video_task_id=t.id AND e.kind='confirmation_rejected' AND e.reason_code='INSUFFICIENT_CREDITS') FROM creation_video_tasks t WHERE t.workspace_id=$1 AND t.project_id=$2`, f.wid, f.project).Scan(&status, &rejected); err != nil || status != "awaiting_confirmation" || rejected != 1 {
		t.Fatalf("rejection missing or duplicated: %s/%d %v", status, rejected, err)
	}
	expired := req
	expired.ID = "expired-outcome-quote"
	clock := f.service.now
	f.service.now = func() time.Time { return f.now().Add(-time.Hour) }
	_, err := f.service.CreateQuote(ctx, f.session, expired)
	f.service.now = clock
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, expired.ID, "expired-denied"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("expired quote confirmed", err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_events WHERE kind='confirmation_rejected' AND reason_code='QUOTE_EXPIRED'`).Scan(&rejected); err != nil || rejected != 1 {
		t.Fatal("expired rejection lost", rejected, err)
	}
	originalOwner, originalCreation, originalClock := f.service.transactions, f.service.creation, f.service.now
	phaseTime := f.now()
	f.service.now = func() time.Time { return phaseTime }
	f.service.creation = f.creationAt(t, f.service.now)
	f.service.transactions = &rejectionHookOwner{parent: originalOwner, beforeSecond: func() error { phaseTime = phaseTime.Add(2 * time.Minute); return nil }}
	err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "delayed-rejection")
	f.service.transactions, f.service.creation, f.service.now = originalOwner, originalCreation, originalClock
	if !errors.Is(err, kernel.ErrConflict) {
		t.Fatal(err)
	}
	var occurredAt, recordedAt time.Time
	if err := f.db.QueryRow(`SELECT occurred_at,recorded_at FROM creation_task_events WHERE reason_code='INSUFFICIENT_CREDITS' ORDER BY recorded_at DESC LIMIT 1`).Scan(&occurredAt, &recordedAt); err != nil || !occurredAt.Equal(f.now()) || !recordedAt.Equal(f.now().Add(2*time.Minute)) {
		t.Fatalf("rejection lost occurrence/recording order: %v %v %v", occurredAt, recordedAt, err)
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	f.service.transactions = &rejectionHookOwner{parent: originalOwner, beforeSecond: func() error { cancel(); return nil }}
	err = f.service.ConfirmQuoteAndSubmit(canceledCtx, f.session, f.wid, f.project, req.ID, "canceled-after-decision")
	f.service.transactions = originalOwner
	cancel()
	if !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("request cancellation erased a known rejection: %v", err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_rejection_record() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test rejection record failed'; END $$; CREATE TRIGGER fail_rejection_record BEFORE INSERT ON creation_task_events FOR EACH ROW WHEN (NEW.kind='confirmation_rejected') EXECUTE FUNCTION fail_rejection_record()`); err != nil {
		t.Fatal(err)
	}
	err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "failed-rejection-record")
	if _, dropErr := f.db.Exec(`DROP FUNCTION fail_rejection_record() CASCADE`); dropErr != nil {
		t.Fatal(dropErr)
	}
	if err == nil || errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("rejection persistence failure hidden as ordinary denial: %v", err)
	}
	owner := f.service.transactions
	f.service.transactions = &rejectionHookOwner{parent: owner, beforeSecond: func() error {
		_, err := f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID)
		return err
	}}
	err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "revoked-before-record")
	f.service.transactions = owner
	if !errors.Is(err, kernel.ErrUnauthenticated) {
		t.Fatalf("revoked session wrote rejection record: %v", err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_task_events WHERE kind='confirmation_rejected'`).Scan(&rejected); err != nil || rejected != 4 {
		t.Fatal("revoked recording changed event history", rejected, err)
	}
	f.session, _, err = f.auth.Login(ctx, identity.Merchant, f.session.Email, "input-admission-fixture-only", "", "after-rejection-revocation")
	if err != nil {
		t.Fatal(err)
	}
	var reservations, runs int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs)`).Scan(&reservations, &runs); err != nil || reservations != 0 || runs != 0 {
		t.Fatal("rejected confirmation created execution", reservations, runs, err)
	}
}

func (o *rejectionHookOwner) RevalidateWorkspaceTx(ctx context.Context, tx *sql.Tx, s identity.Session, wid string) error {
	return o.parent.RevalidateWorkspaceTx(ctx, tx, s, wid)
}
