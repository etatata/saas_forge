package billing

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

func costNumber(v string) *string { return &v }
func costObservation() CostObservation {
	return CostObservation{Currency: "CNY", Estimate: costNumber("2.50"), State: "unknown", Unit: "second", PriceRef: "test:rate-v1", EvidenceID: kernel.NewID(), SourceRef: "test:provider-response", OccurredAt: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)}
}

func TestCostObservationKeepsUnknownDistinctFromFreeAndNormalizesExactly(t *testing.T) {
	in := costObservation()
	first, err := PlanCostRevision(nil, in, "observation", "")
	if err != nil || first.Revision != 1 || first.Actual != nil || first.Estimate == nil || *first.Estimate != "2.5" {
		t.Fatal("unknown actual became zero or estimate lost", first, err)
	}
	*in.Estimate = "999"
	if *first.Estimate != "2.5" {
		t.Fatal("immutable cost aliases caller memory")
	}
	zero := costObservation()
	zero.State, zero.Actual = "provider_reported", costNumber("0")
	if _, err := PlanCostRevision(nil, zero, "observation", ""); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unproven free cost accepted", err)
	}
	zero.FreeConfirmed = true
	if r, err := PlanCostRevision(nil, zero, "observation", ""); err != nil || r.Actual == nil || *r.Actual != "0" {
		t.Fatal("explicit free evidence not preserved", r, err)
	}
	for _, amount := range []string{"-1", "NaN", "1e2", "0.0000000000000000001", "1000000000000000000"} {
		bad := costObservation()
		bad.Estimate = &amount
		if _, err := PlanCostRevision(nil, bad, "observation", ""); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatal("inexact or unbounded monetary value accepted", amount, err)
		}
	}
}

func TestCostRevisionAppendsReconciliationAndExplicitAdjustmentWithoutRewriting(t *testing.T) {
	in := costObservation()
	one, err := PlanCostRevision(nil, in, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	in.EvidenceID, in.State, in.Actual = kernel.NewID(), "provider_reported", costNumber("3.100000000000000001")
	two, err := PlanCostRevision([]CostRevision{one}, in, "observation", "")
	if err != nil || two.Revision != 2 || two.Actual == nil || *two.Actual != "3.100000000000000001" {
		t.Fatal(two, err)
	}
	in.EvidenceID, in.State = kernel.NewID(), "reconciled"
	three, err := PlanCostRevision([]CostRevision{one, two}, in, "observation", "")
	if err != nil || three.Revision != 3 {
		t.Fatal(three, err)
	}
	history := []CostRevision{one, two, three}
	before := append([]CostRevision(nil), history...)
	if replay, err := PlanCostRevision(history, in, "observation", ""); err != nil || !reflect.DeepEqual(replay, three) {
		t.Fatal("duplicate evidence generated another charge", replay, err)
	}
	in.Actual = costNumber("2.900000000000000001")
	if _, err := PlanCostRevision(history, in, "adjustment", "invoice_correction"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same evidence mutated economic facts", err)
	}
	in.EvidenceID = kernel.NewID()
	if _, err := PlanCostRevision(history, in, "observation", ""); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("bill correction bypassed adjustment", err)
	}
	four, err := PlanCostRevision(history, in, "adjustment", "invoice_correction")
	if err != nil || four.Revision != 4 || four.PreviousActual == nil || *four.PreviousActual != *three.Actual || four.Delta == nil || *four.Delta != "-0.2" || !reflect.DeepEqual(history, before) {
		t.Fatal("correction lost original amount/reason or rounded", four, err)
	}
	if *three.Actual != "3.100000000000000001" || *one.Estimate != "2.5" {
		t.Fatal("new revision changed a previous pointed-to value")
	}
	unknown := costObservation()
	if _, err := PlanCostRevision(append(history, four), unknown, "observation", ""); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("known cost regressed to unknown", err)
	}
}

func TestCostAllocationPreservesFreeSharedParticipants(t *testing.T) {
	in := costObservation()
	in.State, in.Actual, in.FreeConfirmed = "provider_reported", costNumber("0"), true
	r, err := PlanCostRevision(nil, in, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	shares := []CostShare{{UnitID: kernel.NewID(), TaskID: kernel.NewID(), Amount: "0"}, {UnitID: kernel.NewID(), TaskID: kernel.NewID(), Amount: "0"}}
	a, err := PlanCostAllocation(r, 0, shares, "0")
	if err != nil || len(a.Shares) != 2 || a.Shares[0].Amount != "0" || a.Shares[1].Amount != "0" {
		t.Fatal("free shared call lost its participating units", a, err)
	}
}

func TestCostAllocationConservesExactOriginalCurrencyAndFreezesVersion(t *testing.T) {
	in := costObservation()
	in.State, in.Actual = "provider_reported", costNumber("1.000000000000000001")
	r, err := PlanCostRevision(nil, in, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	shares := []CostShare{{UnitID: kernel.NewID(), TaskID: kernel.NewID(), Amount: "0.4"}, {UnitID: kernel.NewID(), TaskID: kernel.NewID(), Amount: "0.300000000000000001"}}
	a, err := PlanCostAllocation(r, 0, shares, "0.30")
	if err != nil || a.Version != 1 || a.CostRevision != r.Revision || a.Unallocated != "0.3" || len(a.Shares) != 2 {
		t.Fatal("allocation did not conserve source", a, err)
	}
	shares[0].Amount = "0.7"
	if _, err := PlanCostAllocation(r, a.Version, shares, "0.3"); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("overallocated shared cost", err)
	}
	if _, err := PlanCostAllocation(r, a.Version, nil, "1"); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("lost sub-minor decimal share", err)
	}
	duplicate := append([]CostShare(nil), a.Shares...)
	duplicate[1].UnitID, duplicate[1].TaskID = duplicate[0].UnitID, duplicate[0].TaskID
	if _, err := PlanCostAllocation(r, 0, duplicate, a.Unallocated); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("duplicate share accepted", err)
	}
	unknown, _ := PlanCostRevision(nil, costObservation(), "observation", "")
	if _, err := PlanCostAllocation(unknown, 0, nil, "0"); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unknown actual was allocated as free", err)
	}
}
