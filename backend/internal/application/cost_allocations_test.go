package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	billingreadmodel "dianying.local/backend/internal/billing/readmodel/costs"
	"dianying.local/backend/internal/kernel"
)

func readAccountingReport(t *testing.T, f admissionFixture) billing.CostReport {
	t.Helper()
	var report billing.CostReport
	if err := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		var err error
		report, err = billing.ReadCostReportTx(context.Background(), billingreadmodel.NewCostQueries(tx), f.wid, f.now().Add(-time.Hour), f.now().Add(time.Hour), 1000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return report
}

func TestCostAllocationUsesExactSourceRevisionAndRejectsForgedTaskOwnership(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	ctx := context.Background()
	command := accountingCommand(f, a, proofs)
	observation := proofs[command.EvidenceID]
	actual := "3.4"
	observation.State, observation.Actual = "provider_reported", &actual
	proofs[command.EvidenceID] = observation
	receipt, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	var task string
	if err := f.db.QueryRow(`SELECT video_task_id::text FROM workflow_runs WHERE id=$1`, a.RunID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	allocationProofs := map[string]billing.VerifiedCostAllocation{}
	cfg := costs.config
	cfg.AllocationProof = func(_ context.Context, _ *sql.Tx, in billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error) {
		proof, exists := allocationProofs[in.EvidenceID]
		if !exists {
			return billing.VerifiedCostAllocation{}, kernel.ErrNotFound
		}
		return proof, nil
	}
	costs, err = NewCostAccounting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	in := billing.CostAllocationCommand{WorkspaceID: f.wid, EventID: receipt.Event.ID, ActionID: kernel.NewID(), EvidenceID: kernel.NewID(), ExpectedCostRevision: 1}
	originalCommand := in
	allocationProofs[in.EvidenceID] = billing.VerifiedCostAllocation{EvidenceID: in.EvidenceID, CostRevision: 1, Shares: []billing.CostShare{{UnitID: a.UnitID, TaskID: task, Amount: "2"}}, Unallocated: "1.4", ReasonCode: "initial"}
	first, err := costs.Allocate(ctx, in)
	if err != nil || first.Version != 1 || first.CostRevision != 1 {
		t.Fatal("source allocation failed", first, err)
	}
	report := readAccountingReport(t, f)
	if len(report.Rows) != 1 || report.Rows[0].AllocationState != "current" || *report.Totals[0].Allocated != "2" || *report.Totals[0].Unallocated != "1.4" {
		t.Fatal("source allocation not reflected in current report", report)
	}
	corrected := "1.9"
	observation.EvidenceID, observation.Actual = kernel.NewID(), &corrected
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision, command.Kind, command.ReasonCode = observation.EvidenceID, kernel.NewID(), 1, "adjustment", "invoice_correction"
	if _, err := costs.Record(ctx, command); err != nil {
		t.Fatal(err)
	}
	report = readAccountingReport(t, f)
	if report.Rows[0].AllocationState != "stale" || *report.Totals[0].Allocated != "0" || *report.Totals[0].Unallocated != "1.9" {
		t.Fatal("adjustment silently changed historical allocation", report)
	}
	if replay, err := costs.Allocate(ctx, in); err != nil || replay.ID != first.ID {
		t.Fatal("exact historical allocation receipt was lost", replay, err)
	}
	in.ActionID, in.EvidenceID, in.ExpectedCostRevision, in.ExpectedAllocationVersion = kernel.NewID(), kernel.NewID(), 2, 1
	allocationProofs[in.EvidenceID] = billing.VerifiedCostAllocation{EvidenceID: in.EvidenceID, CostRevision: 2, Shares: []billing.CostShare{{UnitID: a.UnitID, TaskID: kernel.NewID(), Amount: "1.5"}}, Unallocated: "0.4", ReasonCode: "cost_revision"}
	if _, err := costs.Allocate(ctx, in); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("arbitrary task accepted as a cost target", err)
	}
	valid := allocationProofs[in.EvidenceID]
	valid.Shares[0].TaskID = task
	allocationProofs[in.EvidenceID] = valid
	second, err := costs.Allocate(ctx, in)
	if err != nil || second.Version != 2 || second.CostRevision != 2 {
		t.Fatal("explicit allocation could not replace stale source", second, err)
	}
	report = readAccountingReport(t, f)
	if report.Rows[0].AllocationState != "current" || *report.Totals[0].Allocated != "1.5" || *report.Totals[0].Unallocated != "0.4" {
		t.Fatal(report)
	}
	observation.EvidenceID, observation.State, observation.PriceRef = kernel.NewID(), "reconciled", "test:reconciled-price-v3"
	observation.Estimate = nil
	proofs[observation.EvidenceID] = observation
	command.ActionID, command.EvidenceID, command.ExpectedRevision, command.Kind, command.ReasonCode = kernel.NewID(), observation.EvidenceID, 2, "observation", ""
	if _, err := costs.Record(ctx, command); err != nil {
		t.Fatal(err)
	}
	report = readAccountingReport(t, f)
	if report.Rows[0].AllocationState != "current" || report.Rows[0].Allocation.CostRevision != 2 || *report.Totals[0].Allocated != "1.5" || *report.Totals[0].Reconciled != "1.9" || report.Rows[0].EstimateReceipt == nil || report.Rows[0].EstimateReceipt.PriceRef == report.Rows[0].Receipt.PriceRef {
		t.Fatal("reconciliation rewrote allocation or estimation provenance", report)
	}
	cfg = costs.config
	cfg.PolicyRef = "test:cost-policy-v2"
	upgraded, err := NewCostAccounting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := upgraded.Allocate(ctx, originalCommand); err != nil || replay.ID != first.ID || replay.PolicyRef != first.PolicyRef {
		t.Fatal("producer policy upgrade lost original allocation receipt", replay, err)
	}
	for n, amount := range []string{"3", "1.9"} {
		observation.EvidenceID, observation.Actual = kernel.NewID(), &amount
		proofs[observation.EvidenceID] = observation
		command.ActionID, command.EvidenceID, command.ExpectedRevision, command.Kind, command.ReasonCode = kernel.NewID(), observation.EvidenceID, int64(3+n), "adjustment", "invoice_correction"
		if _, err := costs.Record(ctx, command); err != nil {
			t.Fatal(err)
		}
	}
	report = readAccountingReport(t, f)
	if report.Rows[0].AllocationState != "stale" || *report.Totals[0].Allocated != "0" || *report.Totals[0].Unallocated != "1.9" {
		t.Fatal("round-trip correction silently reactivated historical allocation", report)
	}
	observation.EvidenceID = kernel.NewID()
	proofs[observation.EvidenceID] = observation
	command.ActionID, command.EvidenceID, command.ExpectedRevision, command.Kind, command.ReasonCode = kernel.NewID(), observation.EvidenceID, 5, "observation", ""
	if _, err := costs.Record(ctx, command); err != nil {
		t.Fatal(err)
	}
	report = readAccountingReport(t, f)
	if report.Rows[0].AllocationState != "stale" {
		t.Fatal("later reconciliation hid intervening corrections", report)
	}
}
