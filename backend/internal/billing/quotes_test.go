package billing_test

import (
	"context"
	"dianying.local/backend/internal/billing"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

func TestQuoteConfirmationIsIdempotentAndReservesOnce(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-q", 100); err != nil {
		t.Fatal(err)
	}
	q, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: "quote-1", Lines: []billing.QuoteLineSpec{priceLine("shot", "15", "1", "2")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.ConfirmQuote(ctx, f.session, f.wid, q.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ConfirmQuote(ctx, f.session, f.wid, q.ID); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 70 || w.Reserved != 30 {
		t.Fatalf("quote reserved twice: %#v %v", w, err)
	}
	var reservations, events int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_ledger WHERE workspace_id=$1 AND business_key=$2 AND kind='generation_reserve'`, f.wid, "quote:"+q.ID).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_dispatch_outbox WHERE workspace_id=$1 AND business_key=$2`, f.wid, "quote:"+q.ID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if reservations != 1 || events != 1 {
		t.Fatalf("duplicate confirmation: reservations=%d outbox=%d", reservations, events)
	}
}

func TestQuoteExpiryUsesInjectedClock(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-expiry", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: "quote-expiry", Lines: []billing.QuoteLineSpec{priceLine("shot", "10", "1", "2")}}); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(15 * 60)
	if err := f.s.ConfirmQuote(ctx, f.session, f.wid, "quote-expiry"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("expired quote accepted: %v", err)
	}
	var reservations int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_reservations WHERE workspace_id=$1 AND business_key='quote:quote-expiry'`, f.wid).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if reservations != 0 {
		t.Fatalf("expired quote created reservation: %d", reservations)
	}
}

func TestPersistedLegacyOrInconsistentQuoteCannotReserve(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO billing_units(id,workspace_id,business_key,quote_snapshot,expires_at) VALUES($1,$2,'quote:legacy', '{"estimateCredits":10,"maxCredits":20}', $3)`, identity.NewID(), f.wid, f.now().Add(15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ConfirmQuote(ctx, f.session, f.wid, "legacy"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("persisted amount-only quote accepted: %v", err)
	}
	if _, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: "canonical", Lines: []billing.QuoteLineSpec{priceLine("shot", "15", "1", "2")}}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, path, value string }{{"bad-total", "{maxCredits}", "19"}, {"bad-line", "{lines,0,maxCredits}", `"1"`}, {"malformed-total", "{maxCredits}", `"unknown"`}} {
		if _, err := f.db.Exec(`INSERT INTO billing_units(id,workspace_id,business_key,quote_snapshot,expires_at) SELECT $1,workspace_id,$2,jsonb_set(quote_snapshot,$3::text[],$4::jsonb),expires_at FROM billing_units WHERE business_key='quote:canonical'`, identity.NewID(), "quote:"+test.name, test.path, test.value); err != nil {
			t.Fatal(err)
		}
		if err := f.s.ConfirmQuote(ctx, f.session, f.wid, test.name); !errors.Is(err, identity.ErrConflict) {
			t.Errorf("inconsistent %s quote accepted: %v", test.name, err)
		}
	}
	balance, err := f.s.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Available != 100 || balance.Reserved != 0 {
		t.Fatalf("rejected historical quote changed money: %+v %v", balance, err)
	}

}
