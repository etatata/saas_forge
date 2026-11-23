package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

func TestMarketingIncrementSettlementReturnsAndClosesExactReservations(t *testing.T) {
	assertMarketingIncrementDelivery(t, false)
}

func TestMarketingIncrementDeliveryExpiryReleasesExactHolds(t *testing.T) {
	assertMarketingIncrementDelivery(t, true)
}

func assertMarketingIncrementDelivery(t *testing.T, expire bool) {
	t.Helper()
	f, admitted, _ := m1GenerationFixture(t)
	ctx := context.Background()
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	baseLine, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		t.Fatal(err)
	}
	baseQuote := ""
	incrementQuote := "settlement-test-increment-" + kernel.NewID()
	var incrementUnit string
	transact := func(fn func(*billingstore.Store) error) error {
		return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error { return fn(billingstore.New(tx)) })
	}
	if err = transact(func(store *billingstore.Store) error {
		var err error
		baseQuote, err = store.GenerationQuoteID(ctx, f.wid, budget.BaseUnitID)
		if err != nil {
			return err
		}
		line := baseLine.QuoteLineSpec
		line.Quantity, line.MaxQuantity = "8", "8"
		coverage, err := billing.PlanMarketingCoverage(budget.Lines, []billing.QuoteLineSpec{line})
		if err != nil {
			return err
		}
		scope, err := json.Marshal(map[string]string{"kind": "marketing_increment", "budgetId": budget.ID, "budgetRevision": budget.Revision})
		if err != nil {
			return err
		}
		if err = f.service.billing.CreateQuoteTx(ctx, store, f.wid, billing.QuoteSpec{ID: incrementQuote, ProjectRef: f.project, Scope: scope, Lines: coverage.Additional, ParameterSnapshot: budget.ParameterSnapshot}, f.now().Add(time.Hour)); err != nil {
			return err
		}
		if _, err = f.service.billing.ConfirmQuoteTx(ctx, store, f.wid, incrementQuote, f.now); err != nil {
			return err
		}
		if _, err = f.service.billing.AddMarketingGrantTx(ctx, store, budget, incrementQuote, coverage); err != nil {
			return err
		}
		quote, err := store.ReadQuote(ctx, f.wid, incrementQuote, false)
		incrementUnit = quote.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	apply := func(quote string, fact billing.SettlementFact, abort error) (out billing.SettlementReceipt, err error) {
		err = transact(func(store *billingstore.Store) error {
			out, err = f.service.billing.ApplySettlementTx(ctx, store, f.wid, quote, baseLine.Key, fact.ProofID, fact.ProofID, func(_ context.Context, _, _, _, _ string) (billing.SettlementFact, error) { return fact, nil })
			if err != nil {
				return err
			}
			return abort
		})
		return out, err
	}
	amount := func(unit, kind string) int64 {
		var value int64
		if err := f.db.QueryRow(`SELECT coalesce(sum(amount),0) FROM billing_ledger WHERE workspace_id=$1 AND billing_unit_id=$2 AND kind=$3`, f.wid, unit, kind).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	newCompletion := func(quantity string) billing.SettlementFact {
		output := kernel.NewID()
		return billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: output, OutputID: output, OutputDigest: strings.Repeat("a", 64), Quantity: quantity, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID(), RepairScopeID: budget.ID}
	}
	if _, err = apply(incrementQuote, newCompletion("7"), nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("increment settled without original cumulative history", err)
	}
	for _, finish := range []func() error{
		func() error { return f.service.billing.Settle(ctx, f.session, f.wid, "quote:"+incrementQuote, 1) },
		func() error { return f.service.billing.Release(ctx, f.session, f.wid, "quote:"+incrementQuote, 1) },
	} {
		if err = finish(); !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("legacy API bypassed incremental grant", err)
		}
	}
	first := newCompletion("3")
	a, err := apply(baseQuote, first, nil)
	if err != nil || a.Charged <= 0 || len(a.GrantPostings) != 0 {
		t.Fatal("first completion did not use original reservation", a, err)
	}
	second := newCompletion("4")
	graph := installDeliveryFixtureGraph(t, f)
	work, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(graph))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	_, out, err := publishWorkOutput(ctx, f, claimCompose(t, f), kernel.NewID(), work.ID, media.FileReference{FileID: file, VersionID: version})
	if err != nil {
		t.Fatal(err)
	}
	resource := billing.DeliveryResource{WorkVersionID: work.ID, FileID: file, FileVersionID: version, SHA256: out.File.SHA256}
	binding := func(_ context.Context, wid string, ref billing.DeliveryResource, source billing.DeliverySource) error {
		if wid != f.wid || ref != resource || source.UnitID != graph.Scope.UnitID || source.Fact != second {
			return kernel.ErrConflict
		}
		return nil
	}
	protect := func(quote string) error {
		return transact(func(store *billingstore.Store) error {
			_, err := f.service.billing.ProtectDeliveryTx(ctx, store, f.wid, resource, quote, baseLine.Key, second.ProofID, second.ProofID,
				func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
					return second, nil
				},
				binding)
			return err
		})
	}
	if err = protect(incrementQuote); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("protection attached to a standalone increment", err)
	}
	if err = protect(baseQuote); err != nil {
		t.Fatal("valid cross-grant completion could not protect its exact reservations", err)
	}
	var heldBase, heldIncrement int64
	if err := f.db.QueryRow(`SELECT COALESCE(sum(a.amount) FILTER (WHERE r.billing_unit_id=$2),0),COALESCE(sum(a.amount) FILTER (WHERE r.billing_unit_id=$3),0)
 FROM billing_pending_delivery_allocations a JOIN billing_reservations r ON r.workspace_id=a.workspace_id AND r.id=a.reservation_id
 JOIN billing_pending_delivery_units p ON p.workspace_id=a.workspace_id AND p.id=a.protection_id WHERE p.workspace_id=$1 AND p.proof_id=$4`, f.wid, budget.BaseUnitID, incrementUnit, second.ProofID).Scan(&heldBase, &heldIncrement); err != nil || heldBase != a.Charged || heldIncrement*3 != a.Charged {
		t.Fatal("protection did not pin the original and incremental allocations", heldBase, heldIncrement, err)
	}
	if err = protect(baseQuote); err != nil {
		t.Fatal("pending protection could not replay", err)
	}
	if err := transact(func(store *billingstore.Store) error {
		return f.service.billing.RequireDeliveryFundingTx(ctx, store, f.wid, resource, baseQuote, baseLine.Key, second.ProofID, binding)
	}); err != nil {
		t.Fatal("hydrated cross-grant protection could not authorize its bound resource", err)
	}
	closeFact := billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Available < 1 {
		t.Fatal("fixture has no available balance", balance, err)
	}
	// Simulated refund freeze and ordinary close contend for the same wallet
	// while the exact video protection covers both reservations.
	frozen := make(chan error, 1)
	go func() {
		frozen <- f.service.billing.ReserveRefund(ctx, f.session, f.wid, "simulated-unspent-refund", balance.Available)
	}()
	if _, err = apply(baseQuote, closeFact, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("ordinary close released protected funds", err)
	}
	if err := <-frozen; err != nil {
		t.Fatal("unallocated balance could not freeze independently", err)
	}
	_, err = f.db.Exec(`INSERT INTO billing_pending_delivery_allocations(workspace_id,protection_id,reservation_id,allocation_id,amount)
 SELECT p.workspace_id,p.id,r.id,a.id,1 FROM billing_pending_delivery_units p
 JOIN billing_reservations r ON r.workspace_id=p.workspace_id AND r.kind='refund'
 JOIN billing_credit_allocations a ON a.workspace_id=r.workspace_id AND a.reservation_id=r.id
 WHERE p.workspace_id=$1 AND p.proof_id=$2 LIMIT 1`, f.wid, second.ProofID)
	if err == nil || !strings.Contains(err.Error(), "BILLING_DELIVERY_GRANT_MISMATCH") {
		t.Fatal("SQL allowed borrowing a refund allocation for generation delivery", err)
	}
	if expire {
		var receipt billing.SettlementReceipt
		err := transact(func(store *billingstore.Store) error {
			pending, found, err := store.FindDeliveryProof(ctx, f.wid, second.ProofID)
			if err != nil || !found {
				t.Fatal("missing protection", err)
			}
			timed := deliveryTestStore{store, pending.Deadline}
			p, err := f.service.billing.CloseDeliveryProtectionTx(ctx, timed, f.wid, second.ProofID, kernel.NewID(), deliveryAudit(deliveryFixture{f: f}))
			if err != nil || p.State != "closed" {
				t.Fatal("close exact protection", p, err)
			}
			receipt, found, err = store.ReadSettlementProof(ctx, f.wid, second.ProofID)
			if err != nil || !found {
				t.Fatal("missing waiver receipt", err)
			}
			return nil
		})
		if err != nil || receipt.Released != heldBase+heldIncrement || receipt.ReleaseLedgerID == "" || len(receipt.GrantPostings) != 1 ||
			receipt.GrantPostings[0].Amount != heldIncrement || receipt.GrantPostings[0].UnitID != incrementUnit ||
			amount(budget.BaseUnitID, "generation_release") != heldBase || amount(incrementUnit, "generation_release") != heldIncrement {
			t.Fatal("expired liability did not release the exact holds", receipt, err)
		}
		late, err := apply(baseQuote, second, nil)
		if err != nil || late.ActionID != receipt.ActionID || late.Charged != 0 || amount(incrementUnit, "generation_settle") != 0 {
			t.Fatal("late completion charged the waived liability", late, err)
		}
		return
	}
	injected := errors.New("rollback after posting")
	if _, err = apply(baseQuote, second, injected); !errors.Is(err, injected) || amount(budget.BaseUnitID, "generation_settle") != a.Charged || amount(incrementUnit, "generation_settle") != 0 {
		t.Fatal("failed completion changed either source", err)
	}
	b, err := apply(baseQuote, second, nil)
	if err != nil || b.Charged*3 != a.Charged*4 || b.ChargeLedgerID == "" || len(b.GrantPostings) != 1 || b.GrantPostings[0].Amount*3 != a.Charged || b.GrantPostings[0].UnitID != incrementUnit {
		t.Fatal("cross-grant completion lost original units", b, err)
	}
	replay, err := apply(baseQuote, second, nil)
	b.CreatedAt = replay.CreatedAt // JSON/DB time precision is independent of the action identity.
	if err != nil || !reflect.DeepEqual(b, replay) || amount(budget.BaseUnitID, "generation_settle") != 2*a.Charged || amount(incrementUnit, "generation_settle") != b.GrantPostings[0].Amount {
		t.Fatal("replay duplicated or changed a posting", replay, err)
	}
	refund := billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: b.ActionID, Credits: b.Charged, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	r, err := apply(baseQuote, refund, nil)
	if err != nil || r.Returned != b.Charged || r.ReturnLedgerID == "" || len(r.GrantPostings) != 1 || r.GrantPostings[0].Amount != b.GrantPostings[0].Amount || amount(budget.BaseUnitID, "generation_refund") != a.Charged || amount(incrementUnit, "generation_refund") != r.GrantPostings[0].Amount {
		t.Fatal("refund did not restore the exact charged allocations", r, err)
	}
	refund.ProofID = kernel.NewID()
	if _, err = apply(baseQuote, refund, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("second refund reused completed liability", err)
	}
	if _, err = apply(baseQuote, newCompletion("2"), nil); !errors.Is(err, billing.ErrAdditionalQuoteRequired) {
		t.Fatal("refund restored billable quantity", err)
	}
	closed, err := apply(baseQuote, closeFact, nil)
	if err != nil || closed.Released != b.GrantPostings[0].Amount || closed.ReleaseLedgerID != "" || len(closed.GrantPostings) != 1 || amount(incrementUnit, "generation_release") != closed.Released || amount(budget.BaseUnitID, "generation_release") != 0 {
		t.Fatal("close did not release only the increment remainder", closed, err)
	}
	if _, err = apply(baseQuote, newCompletion("1"), nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("closed range accepted new completion", err)
	}
}
