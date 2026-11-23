package billing_test

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

// Two independent quotes must not turn one confirmation into two reservations.
func TestDifferentQuotesForOneIntentReserveOnlyOnce(t *testing.T) {
	f := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := f.s.Grant(ctx, f.session, f.wid, "intent-grant", 100); err != nil {
		t.Fatal(err)
	}
	intent := kernel.NewID()
	otherID := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'intent-other@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, otherID, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'admin')`, f.wid, otherID); err != nil {
		t.Fatal(err)
	}
	other, _, err := f.auth.Login(ctx, identity.Merchant, "intent-other@example.test", "billing-fixture-only", "", "intent-other")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"intent-first", "intent-second"} {
		if _, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: id, ConfirmationID: intent, Lines: []billing.QuoteLineSpec{priceLine("shot", "10", "1", "1")}}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "billing-intent:"+f.wid+":"+intent); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i, id := range []string{"intent-first", "intent-second"} {
		wg.Add(1)
		go func(id string, session identity.Session) {
			defer wg.Done()
			results <- f.s.ConfirmQuote(ctx, session, f.wid, id)
		}(id, []identity.Session{f.session, other}[i])
	}
	for {
		var waiting int
		if err := f.db.QueryRowContext(ctx, `WITH RECURSIVE waiting AS (
 SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))
 UNION SELECT a.pid FROM pg_stat_activity a JOIN waiting w ON w.pid=ANY(pg_blocking_pids(a.pid))
) SELECT count(*) FROM waiting`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, kernel.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("confirmations: success=%d conflict=%d", successes, conflicts)
	}
	balance, err := f.s.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Available != 90 || balance.Reserved != 10 {
		t.Fatalf("intent charged twice: %+v %v", balance, err)
	}
	var reserved, dispatched int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM billing_dispatch_outbox)`).Scan(&reserved, &dispatched); err != nil {
		t.Fatal(err)
	}
	if reserved != 1 || dispatched != 1 {
		t.Fatalf("duplicate effects: reservations=%d dispatches=%d", reserved, dispatched)
	}
	var winner string
	if err := f.db.QueryRow(`SELECT substring(business_key from 7) FROM billing_units WHERE quote_status='confirmed'`).Scan(&winner); err != nil {
		t.Fatal(err)
	}
	for _, session := range []identity.Session{f.session, other} {
		if err := f.s.ConfirmQuote(ctx, session, f.wid, winner); err != nil {
			t.Fatal("same-quote replay failed", err)
		}
	}
	_, err = f.db.Exec(`UPDATE billing_units SET quote_status='confirmed' WHERE quote_status='open'`)
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "23505" {
		t.Fatalf("database uniqueness guard missing: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE billing_units SET quote_snapshot=quote_snapshot-'confirmationId' WHERE business_key='quote:intent-first'`); err == nil {
		t.Fatal("persisted confirmation binding was removable")
	}
}
