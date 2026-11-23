package billing

import (
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"testing"
)

func settlementLine() QuoteLineSnapshot {
	return QuoteLineSnapshot{QuoteLineSpec: QuoteLineSpec{Key: "video", CreditsPerUnit: "1", MaxQuantity: "2", Quantity: "2", CapabilitySpec: json.RawMessage(`{}`)}, MaxCredits: "2"}
}
func completionFact(logical, quantity string) SettlementFact {
	return SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: logical, OutputID: kernel.NewID(), Quantity: quantity, OutputDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", RepairScopeID: kernel.NewID(), PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()}
}
func TestSettlementCumulativeRoundingPreservesZeroDeltaFacts(t *testing.T) {
	line := settlementLine()
	first := completionFact(kernel.NewID(), "0.5")
	a, err := PlanSettlement(line, nil, first)
	if err != nil || a.Charged != 1 {
		t.Fatalf("first=%+v %v", a, err)
	}
	a.ActionID = kernel.NewID()
	b, err := PlanSettlement(line, []SettlementReceipt{a}, completionFact(kernel.NewID(), "0.5"))
	if err != nil || b.Charged != 0 {
		t.Fatalf("second=%+v %v", b, err)
	}
	b.ActionID = kernel.NewID()
	c, err := PlanSettlement(line, []SettlementReceipt{a, b}, completionFact(kernel.NewID(), "0.01"))
	if err != nil || c.Charged != 1 {
		t.Fatalf("third=%+v %v", c, err)
	}
}
func TestSettlementCoverageDoesNotRestoreSpentAuthorityAfterReturn(t *testing.T) {
	line := settlementLine()
	a, e := PlanSettlement(line, nil, completionFact(kernel.NewID(), "2"))
	if e != nil {
		t.Fatal(e)
	}
	a.ActionID = kernel.NewID()
	refund := SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: a.ActionID, Credits: 2, ProofID: kernel.NewID(), PolicyVersion: M1SettlementPolicy}
	r, e := PlanSettlement(line, []SettlementReceipt{a}, refund)
	if e != nil || r.Returned != 2 {
		t.Fatal(r, e)
	}
	r.ActionID = kernel.NewID()
	if _, e = PlanSettlement(line, []SettlementReceipt{a, r}, completionFact(kernel.NewID(), "0.01")); !errors.Is(e, ErrAdditionalQuoteRequired) {
		t.Fatal("refund restored authority", e)
	}
	if _, e = PlanSettlement(line, []SettlementReceipt{a, r}, refund); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("double return", e)
	}
}
func TestSettlementReplacementAndRepairRemainFreeAndBounded(t *testing.T) {
	line := settlementLine()
	a, e := PlanSettlement(line, nil, completionFact(kernel.NewID(), "1"))
	if e != nil {
		t.Fatal(e)
	}
	a.ActionID = kernel.NewID()
	history := []SettlementReceipt{a}
	for i := 0; i < 2; i++ {
		f := SettlementFact{Kind: "repair", Reason: "objective_defect", RepairScopeID: a.Fact.RepairScopeID, OriginalActionID: a.ActionID, PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()}
		r, e := PlanSettlement(line, history, f)
		if e != nil {
			t.Fatal(e)
		}
		r.ActionID = kernel.NewID()
		history = append(history, r)
		replacement := completionFact(a.Fact.LogicalUnitID, "1.5")
		replacement.Reason = "quality_repair"
		replacement.RepairScopeID = a.Fact.RepairScopeID
		replacement.AuthorizationID = r.ActionID
		out, e := PlanSettlement(line, history, replacement)
		if e != nil || out.Charged != 0 {
			t.Fatal(out, e)
		}
		out.ActionID = kernel.NewID()
		history = append(history, out)
	}
	if _, e := PlanSettlement(line, history, SettlementFact{Kind: "repair", Reason: "objective_defect", RepairScopeID: a.Fact.RepairScopeID, OriginalActionID: a.ActionID, PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()}); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("unbounded repair", e)
	}
	bad := completionFact(kernel.NewID(), "1")
	bad.Reason = "included_regeneration"
	if _, e := PlanSettlement(line, history, bad); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("free new unit", e)
	}
}
func TestSettlementCloseReleasesOnlyLineRemainder(t *testing.T) {
	line := settlementLine()
	a, e := PlanSettlement(line, nil, completionFact(kernel.NewID(), "0.5"))
	if e != nil {
		t.Fatal(e)
	}
	a.ActionID = kernel.NewID()
	f := SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()}
	r, e := PlanSettlement(line, []SettlementReceipt{a}, f)
	if e != nil || r.Released != 1 {
		t.Fatal(r, e)
	}
	r.ActionID = kernel.NewID()
	if _, e := PlanSettlement(line, []SettlementReceipt{a, r}, completionFact(kernel.NewID(), "0.5")); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("closed range charged", e)
	}
}

func TestClosedProtectionDoesNotShiftWaivedChargeToLaterOutput(t *testing.T) {
	line := settlementLine()
	first := completionFact(kernel.NewID(), "0.5")
	original, e := PlanSettlement(line, nil, first)
	if e != nil {
		t.Fatal(e)
	}
	original.ActionID = kernel.NewID()
	original.Charged = 0
	original.WaivedCredits = 1
	original.Released = 1
	original.Fact.Kind = "waive"
	next, e := PlanSettlement(line, []SettlementReceipt{original}, completionFact(kernel.NewID(), "0.5"))
	if e != nil || next.Charged != 0 {
		t.Fatal("closed fee charged on next output", next, e)
	}
	next.ActionID = kernel.NewID()
	closed, e := PlanSettlement(line, []SettlementReceipt{original, next}, SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: M1SettlementPolicy, ProofID: kernel.NewID()})
	if e != nil || closed.Released != 1 {
		t.Fatal("waiver released twice", closed, e)
	}
}
