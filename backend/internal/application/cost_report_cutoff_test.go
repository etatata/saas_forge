package application

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	costreadmodel "dianying.local/backend/internal/billing/readmodel/costs"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/kernel"
)

func readTaskAccountingReport(t *testing.T, f admissionFixture, at time.Time, tasks, units []string, attempts ...string) billing.CostReport {
	t.Helper()
	ctx := context.Background()
	var report billing.CostReport
	err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		report, err = billing.ReadTaskCostReportTx(ctx, costreadmodel.NewCostQueries(tx), []billing.TaskCostScope{{WorkspaceID: f.wid, TaskIDs: tasks, UnitIDs: units, AttemptIDs: attempts}}, at, 10)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestTaskCostReportReconstructsReceiptsAtTheCutoff(t *testing.T) {
	ctx := context.Background()
	f, attempt, costs, proofs := accountingFixture(t)
	var taskID, reservationKey string
	if err := f.db.QueryRow(`SELECT r.video_task_id::text, b.business_key
		FROM workflow_runs r JOIN billing_reservations b ON b.workspace_id=r.workspace_id AND b.billing_unit_id=r.billing_unit_id
		WHERE r.workspace_id=$1 AND r.id=$2`, f.wid, attempt.RunID).Scan(&taskID, &reservationKey); err != nil {
		t.Fatal(err)
	}
	tasks, units := []string{taskID}, []string{attempt.UnitID}
	read := func(at time.Time, tasks, units []string) billing.CostReport {
		if len(units) == 1 && units[0] == attempt.UnitID {
			return readTaskAccountingReport(t, f, at, tasks, units, attempt.ID)
		}
		return readTaskAccountingReport(t, f, at, tasks, units)
	}

	command := accountingCommand(f, attempt, proofs)
	initial, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}

	// All later evidence refers back to the same occurrence, regardless of when it was recorded.
	observation := proofs[command.EvidenceID]
	actual := "3.4"
	observation.EvidenceID, observation.State, observation.Actual = kernel.NewID(), "provider_reported", &actual
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision = observation.EvidenceID, kernel.NewID(), 1
	invoice, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	allocated := billing.VerifiedCostAllocation{
		EvidenceID: kernel.NewID(), CostRevision: invoice.Revision, ReasonCode: "initial", Unallocated: "1.4",
		Shares: []billing.CostShare{{UnitID: attempt.UnitID, TaskID: taskID, Amount: "2"}},
	}
	config := costs.config
	config.AllocationProof = func(context.Context, *sql.Tx, billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error) {
		return allocated, nil
	}
	costs, err = NewCostAccounting(config)
	if err != nil {
		t.Fatal(err)
	}
	allocation, err := costs.Allocate(ctx, billing.CostAllocationCommand{
		WorkspaceID: f.wid, EventID: initial.Event.ID, ActionID: kernel.NewID(), EvidenceID: allocated.EvidenceID,
		ExpectedCostRevision: invoice.Revision,
	})
	if err != nil {
		t.Fatal(err)
	}

	corrected := "2.9"
	observation.EvidenceID, observation.Actual = kernel.NewID(), &corrected
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision = observation.EvidenceID, kernel.NewID(), invoice.Revision
	command.Kind, command.ReasonCode = "adjustment", "invoice_correction"
	correction, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Settle(ctx, f.session, f.wid, reservationKey, 5); err != nil {
		t.Fatal(err)
	}
	var posting string
	if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE business_key=$1`, reservationKey+":settle").Scan(&posting); err != nil {
		t.Fatal(err)
	}
	if err := costs.LinkLedger(ctx, billing.CostLedgerLink{
		WorkspaceID: f.wid, EventID: initial.Event.ID, UnitID: attempt.UnitID, LedgerID: posting,
	}); err != nil {
		t.Fatal(err)
	}
	var linkedAt time.Time
	if err := f.db.QueryRow(`SELECT linked_at FROM billing_cost_unit_links WHERE workspace_id=$1 AND event_id=$2 AND ledger_id=$3`, f.wid, initial.Event.ID, posting).Scan(&linkedAt); err != nil {
		t.Fatal(err)
	}

	if before := read(initial.RecordedAt.Add(-time.Microsecond), tasks, units); len(before.Rows) != 0 {
		t.Fatal("unrecorded cost was included", before)
	}
	if unrelated := read(linkedAt, []string{kernel.NewID()}, []string{kernel.NewID()}); len(unrelated.Rows) != 0 {
		t.Fatal("unrelated workspace costs were included", unrelated)
	}
	beforeInvoice := read(initial.RecordedAt, tasks, units)
	if len(beforeInvoice.Rows) != 1 || beforeInvoice.Rows[0].Receipt.ID != initial.ID || beforeInvoice.Rows[0].Receipt.Actual != nil ||
		beforeInvoice.Rows[0].EstimateReceipt == nil || beforeInvoice.Rows[0].EstimateReceipt.ID != initial.ID ||
		beforeInvoice.Rows[0].LastAdjustmentRevision != 0 || beforeInvoice.Rows[0].Allocation != nil || beforeInvoice.Credits.LedgerCount != 0 {
		t.Fatal("later evidence changed the estimated state", beforeInvoice)
	}
	if beforeShare := read(invoice.RecordedAt, tasks, nil); len(beforeShare.Rows) != 0 {
		t.Fatal("later allocation introduced an earlier cohort cost", beforeShare)
	}
	shared := read(allocation.RecordedAt, tasks, nil)
	if len(shared.Rows) != 1 || shared.Rows[0].Receipt.ID != invoice.ID || shared.Rows[0].Allocation == nil ||
		shared.Rows[0].Allocation.Version != allocation.Version || shared.Rows[0].Allocation.CostRevision != invoice.Revision || shared.Rows[0].AllocationState != "current" || shared.Rows[0].LastAdjustmentRevision != 0 {
		t.Fatal("earlier verified allocation was not recovered", shared)
	}
	adjusted := read(correction.RecordedAt, tasks, units)
	if len(adjusted.Rows) != 1 || adjusted.Rows[0].Receipt.ID != correction.ID || adjusted.Rows[0].LastAdjustmentRevision != correction.Revision ||
		adjusted.Rows[0].AllocationState != "stale" || adjusted.Credits.LedgerCount != 0 {
		t.Fatal("adjustment and ledger were not cut off independently", adjusted)
	}
	latest := read(linkedAt, tasks, units)
	if len(latest.Rows) != 1 || latest.Credits.Settled != "5" || latest.Credits.LedgerCount != 1 {
		t.Fatal("effective settlement was duplicated or omitted", latest)
	}

	// The billing application clock can be ahead of the DB clock that timestamps links.
	futurePosting := billingstore.NewService(f.transactions, func() time.Time { return linkedAt.AddDate(0, 0, 7) })
	if err := futurePosting.Refund(ctx, f.session, f.wid, reservationKey, 2); err != nil {
		t.Fatal(err)
	}
	var refund string
	if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE business_key=$1`, reservationKey+":refund").Scan(&refund); err != nil {
		t.Fatal(err)
	}
	if err := costs.LinkLedger(ctx, billing.CostLedgerLink{WorkspaceID: f.wid, EventID: initial.Event.ID, UnitID: attempt.UnitID, LedgerID: refund}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT linked_at FROM billing_cost_unit_links WHERE workspace_id=$1 AND event_id=$2 AND ledger_id=$3`, f.wid, initial.Event.ID, refund).Scan(&linkedAt); err != nil {
		t.Fatal(err)
	}
	beforeRefund := read(linkedAt, tasks, units)
	if beforeRefund.Credits.Settled != "5" || beforeRefund.Credits.Returned != "0" || beforeRefund.Credits.LedgerCount != 1 {
		t.Fatal("a later posting leaked through an earlier link", beforeRefund)
	}

	allocated = billing.VerifiedCostAllocation{
		EvidenceID: kernel.NewID(), CostRevision: correction.Revision, ReasonCode: "cost_revision", Unallocated: corrected,
	}
	replacement, err := costs.Allocate(ctx, billing.CostAllocationCommand{
		WorkspaceID: f.wid, EventID: initial.Event.ID, ActionID: kernel.NewID(), EvidenceID: allocated.EvidenceID,
		ExpectedCostRevision: correction.Revision, ExpectedAllocationVersion: allocation.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	olderAllocation := read(allocation.RecordedAt, tasks, nil)
	if len(olderAllocation.Rows) != 1 || olderAllocation.Rows[0].Allocation == nil || olderAllocation.Rows[0].Allocation.Version != allocation.Version {
		t.Fatal("a replacement allocation removed a previously visible share", olderAllocation)
	}
	if removed := read(replacement.RecordedAt, tasks, nil); len(removed.Rows) != 0 {
		t.Fatal("an obsolete share still introduced a cost into the cohort", removed)
	}
	creditsOnly := readTaskAccountingReport(t, f, replacement.RecordedAt, tasks, units)
	if len(creditsOnly.Rows) != 0 || creditsOnly.Credits.Settled != "5" || creditsOnly.Credits.LedgerCount != 1 {
		t.Fatal("reallocated expense was retained or its original settlement disappeared", creditsOnly)
	}
	attemptOnly := readTaskAccountingReport(t, f, replacement.RecordedAt, tasks, nil, attempt.ID)
	if len(attemptOnly.Rows) != 1 || attemptOnly.Rows[0].Receipt.ID != correction.ID || attemptOnly.Credits.LedgerCount != 0 {
		t.Fatal("an exact attempt inherited the Credits of its source unit", attemptOnly)
	}

}
