package billing_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/kernel"
)

func settleFixture(t *testing.T) (billingFixture, string) {
	t.Helper()
	f := fixture(t)
	ctx := context.Background()
	q := kernel.NewID()
	if e := f.s.Grant(ctx, f.session, f.wid, "settlement-grant", 100); e != nil {
		t.Fatal(e)
	}
	lines := []billing.QuoteLineSpec{priceLine("video", "1", "2", "2"), priceLine("keyframe", "3", "2", "2")}
	if _, e := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: q, Lines: lines}); e != nil {
		t.Fatal(e)
	}
	if e := f.s.ConfirmQuote(ctx, f.session, f.wid, q); e != nil {
		t.Fatal(e)
	}
	return f, q
}
func technicalFact(quantity string) billing.SettlementFact {
	return billing.SettlementFact{Kind: "complete", Reason: "initial", RepairScopeID: kernel.NewID(), PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID(), LogicalUnitID: kernel.NewID(), OutputID: kernel.NewID(), OutputDigest: strings.Repeat("a", 64), Quantity: quantity}
}
func applyFact(f billingFixture, q, line, action string, fact billing.SettlementFact) (billing.SettlementReceipt, error) {
	var out billing.SettlementReceipt
	e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		store, ok := any(billingstore.New(tx)).(billing.SettlementStore)
		if !ok {
			return billing.ErrUnavailable
		}
		var e error
		out, e = f.s.ApplySettlementTx(context.Background(), store, f.wid, q, line, action, fact.ProofID, func(_ context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
			if wid != f.wid || key != line || proof != fact.ProofID {
				return billing.SettlementFact{}, kernel.ErrConflict
			}
			return fact, nil
		})
		return e
	})
	if e != nil {
		return billing.SettlementReceipt{}, e
	}
	return out, nil
}
func mustFact(t *testing.T, f billingFixture, q, line string, fact billing.SettlementFact) billing.SettlementReceipt {
	t.Helper()
	r, e := applyFact(f, q, line, kernel.NewID(), fact)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func assertSettlementWallet(t *testing.T, f billingFixture, available, reserved int64) {
	t.Helper()
	b, e := f.s.GetBalance(context.Background(), f.session, f.wid)
	if e != nil || b.Available != available || b.Reserved != reserved {
		t.Fatalf("balance=%+v %v", b, e)
	}
	var a, r int64
	if e = f.db.QueryRow(`SELECT COALESCE(sum(available_delta),0),COALESCE(sum(reserved_delta),0) FROM billing_ledger WHERE workspace_id=$1`, f.wid).Scan(&a, &r); e != nil || a != available || r != reserved {
		t.Fatal("ledger rebuild", a, r, e)
	}
}
func TestSettlementFactsAndSourceConservation(t *testing.T) {
	f, q := settleFixture(t)
	first := technicalFact("0.5")
	id := kernel.NewID()
	a, e := applyFact(f, q, "video", id, first)
	if e != nil || a.Charged != 1 {
		t.Fatal(a, e)
	}
	if replay, e := applyFact(f, q, "video", id, first); e != nil || replay.ActionID != id || replay.Charged != 1 {
		t.Fatal("replay", replay, e)
	}
	changed := first
	changed.OutputID = kernel.NewID()
	if _, e = applyFact(f, q, "video", id, changed); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("changed action", e)
	}
	b := mustFact(t, f, q, "video", technicalFact("0.5"))
	if b.Charged != 0 || b.ChargeLedgerID != "" {
		t.Fatal("zero delta", b)
	}
	c := mustFact(t, f, q, "keyframe", technicalFact("2"))
	if c.Charged != 6 {
		t.Fatal(c)
	}
	mustFact(t, f, q, "video", billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
	assertSettlementWallet(t, f, 93, 0)
	returned := mustFact(t, f, q, "video", billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: a.ActionID, Credits: 1, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
	if returned.Returned != 1 {
		t.Fatal(returned)
	}
	assertSettlementWallet(t, f, 94, 0)
	if _, e = applyFact(f, q, "video", kernel.NewID(), billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: b.ActionID, Credits: 1, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("zero difference refunded", e)
	}
	var mismatch int
	if e = f.db.QueryRow(`SELECT count(*) FROM billing_credit_allocations a WHERE a.workspace_id=$1 AND (a.settled_amount+a.released_amount<>a.amount OR a.returned_amount>a.settled_amount)`, f.wid).Scan(&mismatch); e != nil || mismatch != 0 {
		t.Fatal("allocation conservation", mismatch, e)
	}
	var links int
	if e = f.db.QueryRow(`SELECT count(*) FROM billing_consumption_returns x JOIN billing_ledger original ON original.id=x.original_ledger_id JOIN billing_ledger refunded ON refunded.id=x.refund_ledger_id WHERE x.workspace_id=$1 AND original.id=$2 AND refunded.id=$3 AND original.reservation_id=refunded.reservation_id`, f.wid, a.ChargeLedgerID, returned.ReturnLedgerID).Scan(&links); e != nil || links != 1 {
		t.Fatal("refund source", links, e)
	}
	if e = f.s.Settle(context.Background(), f.session, f.wid, "quote:"+q, 1); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("legacy bypass", e)
	}
}
func TestSettlementConcurrentReturnCannotExceedOriginalAndKeepsGrossAuthority(t *testing.T) {
	f, q := settleFixture(t)
	a := mustFact(t, f, q, "video", technicalFact("2"))
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, e := applyFact(f, q, "video", kernel.NewID(), billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: a.ActionID, Credits: 2, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
			errs <- e
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	success, rejected := 0, 0
	for e := range errs {
		if e == nil {
			success++
		} else if errors.Is(e, kernel.ErrConflict) {
			rejected++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatal(success, rejected)
	}
	assertSettlementWallet(t, f, 94, 6)
	if _, e := applyFact(f, q, "video", kernel.NewID(), technicalFact("0.01")); !errors.Is(e, billing.ErrAdditionalQuoteRequired) {
		t.Fatal("returned authority reused", e)
	}
}

func TestSettlementNewCreativeRequiresAdditionalQuoteWithUnusedBudget(t *testing.T) {
	f, quote := settleFixture(t)
	original := mustFact(t, f, quote, "video", technicalFact("1"))
	fact := original.Fact
	fact.Reason = "new_creative"
	fact.ProofID = kernel.NewID()
	fact.OutputID = kernel.NewID()
	action := kernel.NewID()

	if _, err := applyFact(f, quote, "video", action, fact); !errors.Is(err, billing.ErrAdditionalQuoteRequired) {
		t.Fatalf("settling a new creative intent against the original quote: %v", err)
	}
	assertSettlementWallet(t, f, 92, 7)
	var recorded bool
	if err := f.db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM billing_settlement_actions WHERE workspace_id=$1 AND id=$2)`,
		f.wid, action,
	).Scan(&recorded); err != nil || recorded {
		t.Fatalf("rejected intent left a settlement action: %t, %v", recorded, err)
	}
}

func TestSettlementVerifiedReturnReasonsUseOriginalCharge(t *testing.T) {
	for _, reason := range []string{"content_review", "not_accepted", "technical_failure"} {
		t.Run(reason, func(t *testing.T) {
			f, quote := settleFixture(t)
			original := mustFact(t, f, quote, "video", technicalFact("1"))
			fact := billing.SettlementFact{
				Kind: "return", Reason: reason, Credits: 1, PolicyVersion: billing.M1SettlementPolicy,
				ProofID: kernel.NewID(), OriginalActionID: original.ActionID,
			}
			if _, err := applyFact(f, quote, "keyframe", kernel.NewID(), fact); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("return using a charge on another quote line: %v", err)
			}
			assertSettlementWallet(t, f, 92, 7)

			returned := mustFact(t, f, quote, "video", fact)
			replay := mustFact(t, f, quote, "video", fact)
			if returned.Returned != 1 || returned.ReturnLedgerID == "" || replay.ActionID != returned.ActionID ||
				replay.ReturnLedgerID != returned.ReturnLedgerID || returned.ReservationID != original.ReservationID {
				t.Fatalf("verified return did not retain the original charge and receipt: return=%+v replay=%+v", returned, replay)
			}
			assertSettlementWallet(t, f, 93, 7)

			var links int
			if err := f.db.QueryRow(`
				SELECT count(*) FROM billing_consumption_returns
				WHERE workspace_id=$1 AND original_ledger_id=$2 AND refund_ledger_id=$3`,
				f.wid, original.ChargeLedgerID, returned.ReturnLedgerID,
			).Scan(&links); err != nil || links != 1 {
				t.Fatalf("return did not retain its original ledger link: %d, %v", links, err)
			}
		})
	}
}

func TestSettlementReceiptFailureRollsBackEveryPostingAndProjection(t *testing.T) {
	f, q := settleFixture(t)
	if _, e := f.db.Exec(`CREATE FUNCTION reject_settlement_receipt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test receipt failure'; END $$; CREATE TRIGGER test_settlement_failure BEFORE INSERT ON billing_settlement_actions FOR EACH ROW EXECUTE FUNCTION reject_settlement_receipt()`); e != nil {
		t.Fatal(e)
	}
	if _, e := applyFact(f, q, "video", kernel.NewID(), technicalFact("1")); e == nil {
		t.Fatal("failure accepted")
	}
	assertSettlementWallet(t, f, 92, 8)
	var n int
	if e := f.db.QueryRow(`SELECT count(*) FROM billing_ledger WHERE workspace_id=$1 AND kind='generation_settle'`, f.wid).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func TestSettlementRejectsUnverifiedOrWrongReservationFacts(t *testing.T) {
	f, q := settleFixture(t)
	e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		store, ok := any(billingstore.New(tx)).(billing.SettlementStore)
		if !ok {
			return billing.ErrUnavailable
		}
		_, e := f.s.ApplySettlementTx(context.Background(), store, f.wid, q, "video", kernel.NewID(), kernel.NewID(), nil)
		return e
	})
	if !errors.Is(e, billing.ErrUnavailable) {
		t.Fatal(e)
	}
	if _, e = applyFact(f, q, "missing", kernel.NewID(), technicalFact("1")); !errors.Is(e, kernel.ErrNotFound) {
		t.Fatal(e)
	}
	if _, e = applyFact(f, q, "video", kernel.NewID(), billing.SettlementFact{Kind: "close", Reason: "unverified_reason", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}); !errors.Is(e, kernel.ErrInvalid) {
		t.Fatal(e)
	}
	assertSettlementWallet(t, f, 92, 8)
}

func TestLegacyConsumptionReturnRequiresOriginalSettlement(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if e := f.s.Grant(ctx, f.session, f.wid, "source", 100); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Refund(ctx, f.session, f.wid, "unrelated", 10); e == nil {
		t.Fatal("unbacked return minted Credits")
	}
	if e := f.s.Reserve(ctx, f.session, f.wid, "legacy", 20); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Settle(ctx, f.session, f.wid, "legacy", 5); e != nil {
		t.Fatal(e)
	}
	if e := f.s.Refund(ctx, f.session, f.wid, "legacy", 6); e == nil {
		t.Fatal("refund exceeds original settlement")
	}
	assertSettlementWallet(t, f, 80, 15)
}

func TestSettlementRepairBudgetSpansIncrementQuotes(t *testing.T) {
	f, q := settleFixture(t)
	scope := kernel.NewID()
	one := technicalFact("1")
	one.RepairScopeID = scope
	a := mustFact(t, f, q, "video", one)
	var secondRepair billing.SettlementReceipt
	for i := 0; i < 2; i++ {
		secondRepair = mustFact(t, f, q, "video", billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: a.ActionID, RepairScopeID: scope, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
	}
	if r, e := applyFact(f, q, "video", secondRepair.ActionID, secondRepair.Fact); e != nil || r.ActionID != secondRepair.ActionID {
		t.Fatal("repair replay at limit", r, e)
	}
	forged := secondRepair.Fact
	forged.ProofID = kernel.NewID()
	forged.RepairScopeID = kernel.NewID()
	if _, e := applyFact(f, q, "video", kernel.NewID(), forged); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("repair scope changed", e)
	}
	next := kernel.NewID()
	ctx := context.Background()
	if _, e := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: next, Lines: []billing.QuoteLineSpec{priceLine("video", "1", "1", "1")}}); e != nil {
		t.Fatal(e)
	}
	if e := f.s.ConfirmQuote(ctx, f.session, f.wid, next); e != nil {
		t.Fatal(e)
	}
	two := technicalFact("1")
	two.RepairScopeID = scope
	b := mustFact(t, f, next, "video", two)
	if _, e := applyFact(f, next, "video", kernel.NewID(), billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: b.ActionID, RepairScopeID: scope, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("increment reset stage repair budget", e)
	}
}

func TestSettlementFactsAndReturnProjectionsRejectMutation(t *testing.T) {
	f, q := settleFixture(t)
	a := mustFact(t, f, q, "video", technicalFact("1"))
	for name, query := range map[string]string{
		"completion rewrite":           `UPDATE billing_settlement_actions SET charged=0 WHERE workspace_id=$1`,
		"completion deletion":          `DELETE FROM billing_settlement_actions WHERE workspace_id=$1`,
		"unbacked returned projection": `UPDATE billing_credit_allocations SET returned_amount=1 WHERE workspace_id=$1 AND settled_amount>0`,
		"reservation reassignment":     `UPDATE billing_settlement_actions SET reservation_id=gen_random_uuid() WHERE workspace_id=$1`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, e := f.db.Begin()
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback()
			_, e = tx.Exec(query, f.wid)
			if e == nil {
				e = tx.Commit()
			}
			if e == nil {
				t.Fatal("corruption accepted")
			}
		})
	}
	r := mustFact(t, f, q, "video", billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: a.ActionID, Credits: 1, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
	if _, e := f.db.Exec(`DELETE FROM billing_consumption_returns WHERE refund_ledger_id=$1`, r.ReturnLedgerID); e == nil {
		t.Fatal("return source deleted")
	}
	assertSettlementWallet(t, f, 93, 7)
}

func TestSettlementProofReplaySurvivesDifferentActionKey(t *testing.T) {
	f, q := settleFixture(t)
	a := mustFact(t, f, q, "video", technicalFact("2"))
	repair := billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: a.ActionID, RepairScopeID: a.Fact.RepairScopeID, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	r := mustFact(t, f, q, "video", repair)
	replay, e := applyFact(f, q, "video", kernel.NewID(), repair)
	if e != nil || replay.ActionID != r.ActionID {
		t.Fatal("same repair fact consumed twice", replay, e)
	}
	refund := billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: a.ActionID, Credits: 1, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	returned := mustFact(t, f, q, "video", refund)
	replay, e = applyFact(f, q, "video", kernel.NewID(), refund)
	if e != nil || replay.ActionID != returned.ActionID {
		t.Fatal("same return fact consumed twice", replay, e)
	}
	assertSettlementWallet(t, f, 93, 6)
	var count int
	if e = f.db.QueryRow(`SELECT count(*) FROM billing_settlement_actions WHERE workspace_id=$1`, f.wid).Scan(&count); e != nil || count != 3 {
		t.Fatal("duplicate fact receipts", count, e)
	}
}

func TestSettlementRepairBudgetSeparatesCapabilitiesButKeepsOriginalScope(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	q := kernel.NewID()
	if e := f.s.Grant(ctx, f.session, f.wid, "per-stage-repair", 100); e != nil {
		t.Fatal(e)
	}
	video := priceLine("video", "1", "1", "1")
	image := priceLine("image", "3", "1", "1")
	image.CapabilityCode = "image.generate"
	image.Unit = "image"
	if _, e := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: q, Lines: []billing.QuoteLineSpec{video, image}}); e != nil {
		t.Fatal(e)
	}
	if e := f.s.ConfirmQuote(ctx, f.session, f.wid, q); e != nil {
		t.Fatal(e)
	}
	scope := kernel.NewID()
	for _, line := range []string{"video", "image"} {
		initial := technicalFact("1")
		initial.RepairScopeID = scope
		original := mustFact(t, f, q, line, initial)
		for n := 0; n < 2; n++ {
			mustFact(t, f, q, line, billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: original.ActionID, RepairScopeID: scope, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()})
		}
		fact := billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: original.ActionID, RepairScopeID: scope, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
		if _, e := applyFact(f, q, line, kernel.NewID(), fact); !errors.Is(e, kernel.ErrConflict) {
			t.Fatal("third stage repair accepted", line, e)
		}
	}
	assertSettlementWallet(t, f, 96, 0)
}
