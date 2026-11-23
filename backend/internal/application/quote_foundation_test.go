package application

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/platformconfig"
)

func TestQuoteFoundationAlwaysFreezesPublishedParametersWithoutAdminWriteService(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	if f.service.parameters != nil {
		t.Fatal("fixture unexpectedly includes parameter administration service")
	}
	var raw []byte
	if err := f.db.QueryRow(`SELECT quote_snapshot->'parameterSnapshot' FROM billing_units WHERE business_key=$1`, "quote:"+req.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var snapshot platformconfig.OperationParameterSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot) == 0 || snapshot["marketing_regeneration"].Version != "1" || len(snapshot["marketing_regeneration"].Value) == 0 {
		t.Fatal("quote omitted published parameter terms without admin write service")
	}
}
func TestQuoteFoundationParameterReadFailureCannotCreateNewQuote(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	ctx := context.Background()
	req.ID = "unavailable-parameters"
	if _, err := f.db.Exec(`ALTER TABLE platform_operation_parameter_versions RENAME TO temporarily_unavailable_parameters`); err != nil {
		t.Fatal(err)
	}
	out, err := f.service.CreateQuote(ctx, f.session, req)
	if err == nil || out != (billing.Quote{}) {
		t.Fatal("new quote accepted unavailable parameter snapshot", out, err)
	}
	old := req
	old.ID = "bound-quote"
	if receipt, e := f.service.CreateQuote(ctx, f.session, old); e != nil || receipt.ID != "bound-quote" {
		t.Fatal("current parameter outage lost original frozen quote", e)
	}
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_units WHERE business_key='quote:unavailable-parameters'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("failed parameter read saved quote")
	}
}
func TestQuoteFoundationCommitFailureReturnsNoReceipt(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	ctx := context.Background()
	req.ID = "commit-failed-quote"
	before := marketingStateSnapshot(t, f.db)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_new_quote_commit() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_QUOTE_COMMIT';END$$;CREATE CONSTRAINT TRIGGER reject_new_quote_commit AFTER INSERT ON billing_units DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_new_quote_commit()`); err != nil {
		t.Fatal(err)
	}
	out, err := f.service.CreateQuote(ctx, f.session, req)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Message != "SYNTHETIC_QUOTE_COMMIT" || out != (billing.Quote{}) || before != marketingStateSnapshot(t, f.db) {
		t.Fatal("failed quote commit exposed uncommitted receipt or retained changes", out, err)
	}
}

func TestQuoteFoundationEmptyPublishedParameterSetCannotCreateNewQuote(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	req.ID = "empty-parameters"
	// Hide the set in this isolated schema without rewriting published history.
	if _, err := f.db.Exec(`ALTER TABLE platform_operation_parameter_versions RENAME TO original_parameters;CREATE VIEW platform_operation_parameter_versions AS SELECT * FROM original_parameters WHERE false`); err != nil {
		t.Fatal(err)
	}
	out, err := f.service.CreateQuote(context.Background(), f.session, req)
	if err == nil || out != (billing.Quote{}) {
		t.Fatal("new quote accepted an empty published parameter set", out, err)
	}
}

func TestQuoteFoundationApplicationUsesCurrentClockAfterWalletWait(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "application-expiry-grant", 100); err != nil {
		t.Fatal(err)
	}
	clock := &atomic.Int64{}
	clock.Store(f.now().Unix())
	f.service.now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `SELECT id FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`, f.wid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "expired-during-wait")
	}()
	for {
		var n int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(5 * time.Millisecond)
	}
	clock.Add(15 * 60)
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatal("application used the time before its wallet wait", err)
	}
	var runs, reservations, rejections int
	var available, reserved int64
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM creation_task_events WHERE kind='confirmation_rejected' AND reason_code='QUOTE_EXPIRED'),available,reserved FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&runs, &reservations, &rejections, &available, &reserved); err != nil {
		t.Fatal(err)
	}
	if runs != 0 || reservations != 0 || rejections != 1 || available != 100 || reserved != 0 {
		t.Fatal("expired application confirmation retained execution/credits or lost rejection", runs, reservations, rejections, available, reserved)
	}
}
