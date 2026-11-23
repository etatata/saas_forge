package billing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

// A stale timestamp captured before any lock must not admit an expired quote.
func TestQuoteExpiryRecheckedAfterIntentQuoteAndWalletWait(t *testing.T) {
	for _, point := range []string{"intent", "quote", "wallet", "allocation"} {
		t.Run(point, func(t *testing.T) {
			f := fixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := f.s.Grant(ctx, f.session, f.wid, "expiry-wait-grant", 100); err != nil {
				t.Fatal(err)
			}
			intent := kernel.NewID()
			q, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: "expiry-wait", ConfirmationID: intent, Lines: []billing.QuoteLineSpec{priceLine("shot", "10", "1", "2")}})
			if err != nil {
				t.Fatal(err)
			}
			blocker, err := f.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback()
			var pid int
			if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				t.Fatal(err)
			}
			switch point {
			case "intent":
				_, err = blocker.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "billing-intent:"+f.wid+":"+intent)
			case "quote":
				_, err = blocker.ExecContext(ctx, `SELECT id FROM billing_units WHERE workspace_id=$1 AND business_key='quote:expiry-wait' FOR UPDATE`, f.wid)
			case "allocation":
				_, err = blocker.ExecContext(ctx, `SELECT id FROM billing_credit_grant_lots WHERE workspace_id=$1 FOR UPDATE`, f.wid)
			case "wallet":
				_, err = blocker.ExecContext(ctx, `SELECT id FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`, f.wid)
			}
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- f.s.ConfirmQuote(ctx, f.session, f.wid, q.ID) }()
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
			f.clock.Add(15 * 60)
			if err := blocker.Rollback(); err != nil {
				t.Fatal(err)
			}
			err = <-done
			if !errors.Is(err, billing.ErrQuoteExpired) {
				t.Fatal("lock waiter consumed an expired quote", point, err)
			}
			var available, reserved, reservations, dispatch int64
			var status string
			if err := f.db.QueryRow(`SELECT available,reserved,(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM billing_dispatch_outbox),(SELECT quote_status FROM billing_units WHERE business_key='quote:expiry-wait') FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &reserved, &reservations, &dispatch, &status); err != nil {
				t.Fatal(err)
			}
			if available != 100 || reserved != 0 || reservations != 0 || dispatch != 0 || status != "open" {
				t.Fatal("expired lock waiter retained financial effects", available, reserved, reservations, dispatch, status)
			}
		})
	}
}

func TestQuoteCreationCommitFailureReturnsNoReceipt(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if _, err := f.db.Exec(`CREATE FUNCTION reject_quote_receipt() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_QUOTE_COMMIT';END$$;CREATE CONSTRAINT TRIGGER reject_quote_receipt AFTER INSERT ON billing_units DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_quote_receipt()`); err != nil {
		t.Fatal(err)
	}
	q, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: "commit-failed", Lines: []billing.QuoteLineSpec{priceLine("shot", "10", "1", "2")}})
	if err == nil || q != (billing.Quote{}) {
		t.Fatal("quote creation returned an uncommitted receipt", q, err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_units`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("quote commit failure retained facts")
	}
}
