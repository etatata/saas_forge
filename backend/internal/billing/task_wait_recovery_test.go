package billing

import (
	"errors"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestTaskWaitRemainderKeepsGrossConsumptionAfterRefund(t *testing.T) {
	line := settlementLine()
	line.CreditsPerUnit, line.MaxCredits = "2", "4"
	unit, closeID := kernel.NewID(), kernel.NewID()
	first := SettlementReceipt{ActionID: kernel.NewID(), UnitID: unit, LineKey: "video", MeteredQuantity: "0.75", Charged: 2, Fact: SettlementFact{Kind: "complete", LogicalUnitID: kernel.NewID()}}
	refund := SettlementReceipt{ActionID: kernel.NewID(), UnitID: unit, LineKey: "video", Returned: 2, Fact: SettlementFact{Kind: "return"}}
	close := SettlementReceipt{ActionID: closeID, UnitID: unit, LineKey: "video", Released: 2,
		Fact: SettlementFact{Kind: "close", Reason: "unused", ProofID: closeID, PolicyVersion: M1SettlementPolicy}}
	got, err := PlanTaskWaitRemainder(line, []SettlementReceipt{first, refund, close}, unit, closeID)
	if err != nil || got.RemainingQuantity != "1.25" || got.ReleasedCredits != 2 || got.PreviousQuantity != "0.75" || got.CloseActionID != closeID {
		t.Fatalf("incorrect gross remainder: %+v, %v", got, err)
	}
	if _, err := PlanTaskWaitRemainder(line, []SettlementReceipt{first, refund, close}, unit, kernel.NewID()); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("borrowed another action's release: %v", err)
	}
	waived := first
	waived.Fact.Kind, waived.Charged, waived.WaivedCredits = "waive", 0, 2
	if got, err := PlanTaskWaitRemainder(line, []SettlementReceipt{waived, close}, unit, closeID); err != nil || got.ReleasedCredits != 2 || got.RemainingQuantity != "1.25" {
		t.Fatalf("waived deliverable changed released quantity or Credits: %+v, %v", got, err)
	}
	close.Released = 3
	if _, err := PlanTaskWaitRemainder(line, []SettlementReceipt{first, refund, close}, unit, closeID); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("repriced released authority or counted refunded usage twice: %v", err)
	}
}

func TestTaskWaitRemainderSettlementCarriesFractionalUsageAndLogicalUnits(t *testing.T) {
	base := settlementLine()
	base.CreditsPerUnit, base.MaxQuantity, base.MaxCredits = "10", "1.2", "12"
	unit := kernel.NewID()
	first, err := PlanSettlement(base, nil, completionFact(kernel.NewID(), "0.21"))
	if err != nil || first.Charged != 3 {
		t.Fatalf("original consumption: %+v, %v", first, err)
	}
	first.ActionID, first.UnitID = kernel.NewID(), unit
	closeFact := SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()}
	close, err := PlanSettlement(base, []SettlementReceipt{first}, closeFact)
	if err != nil || close.Released != 9 {
		t.Fatalf("original release: %+v, %v", close, err)
	}
	close.ActionID, close.UnitID = closeFact.ProofID, unit
	remaining, err := PlanTaskWaitRemainder(base, []SettlementReceipt{first, close}, unit, close.ActionID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := remaining.CumulativeQuoteSpec(remaining.RemainingQuantity)
	if err != nil {
		t.Fatal(err)
	}
	newLine := QuoteLineSnapshot{QuoteLineSpec: spec, MaxCredits: "9"}
	if _, err := PlanSettlement(newLine, nil, completionFact(first.Fact.LogicalUnitID, "0.21")); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("settled logical unit was opened for new settlement: %v", err)
	}
	newUnit := kernel.NewID()
	next, err := PlanSettlement(newLine, nil, completionFact(kernel.NewID(), "0.18"))
	if err != nil || next.Charged != 1 || next.MeteredQuantity != "0.18" {
		t.Fatalf("expected only the cumulative rounding delta for the new deliverable: %+v, %v", next, err)
	}
	next.ActionID, next.UnitID = kernel.NewID(), newUnit
	zero, err := PlanSettlement(newLine, []SettlementReceipt{next}, completionFact(kernel.NewID(), "0.01"))
	if err != nil || zero.Charged != 0 || zero.MeteredQuantity != "0.01" {
		t.Fatalf("zero-delta delivery lost its quantity: %+v, %v", zero, err)
	}
	zero.ActionID, zero.UnitID = kernel.NewID(), newUnit
	closeFact.ProofID = kernel.NewID()
	closed, err := PlanSettlement(newLine, []SettlementReceipt{next, zero}, closeFact)
	if err != nil || closed.Released != 8 {
		t.Fatalf("new reservation reopened original funding or released the wrong amount: %+v, %v", closed, err)
	}
	closed.ActionID, closed.UnitID = closeFact.ProofID, newUnit
	remaining, err = PlanTaskWaitRemainder(newLine, []SettlementReceipt{next, zero, closed}, newUnit, closed.ActionID)
	if err != nil || remaining.PreviousQuantity != "0.4" || remaining.RemainingQuantity != "0.8" {
		t.Fatalf("second expiry lost prior usage: %+v, %v", remaining, err)
	}
	spec, err = remaining.CumulativeQuoteSpec(remaining.RemainingQuantity)
	if err != nil || spec.CoveredCredits != "4" {
		t.Fatalf("second recovery failed to carry the cumulative offset: %+v, %v", spec, err)
	}
	newLine = QuoteLineSnapshot{QuoteLineSpec: spec, MaxCredits: "8"}
	for _, prior := range []SettlementReceipt{first, next, zero} {
		if _, err := PlanSettlement(newLine, nil, completionFact(prior.Fact.LogicalUnitID, "0.1")); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("second renewal reopened a metered unit: %v", err)
		}
	}
	if _, err := PlanSettlement(newLine, nil, completionFact(kernel.NewID(), "0.81")); !errors.Is(err, ErrAdditionalQuoteRequired) {
		t.Fatalf("second renewal exceeded the original scope: %v", err)
	}
}
