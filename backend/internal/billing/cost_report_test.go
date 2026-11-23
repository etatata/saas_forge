package billing

import (
	"errors"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func costReportRow(t *testing.T, wid, amount string) CostReportRow {
	t.Helper()
	in := costObservation()
	if amount != "" {
		in.Actual, in.State = costNumber(amount), "provider_reported"
		in.FreeConfirmed = amount == "0"
	}
	r, err := PlanCostRevision(nil, in, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	event := CostEvent{ID: kernel.NewID(), Origin: CostOrigin{WorkspaceID: wid, SourceKind: "ai", SourceID: kernel.NewID(), UnitID: kernel.NewID(), Provider: "bailian", AccountRef: "test-account", Region: "cn-beijing", RequestKey: kernel.NewID(), Component: "generation", OccurredAt: in.OccurredAt}, CreatedAt: in.OccurredAt}
	return CostReportRow{Event: event, Receipt: CostReceipt{ID: kernel.NewID(), Event: event, CostRevision: r, PolicyRef: "test:cost-policy-v1", RecordedAt: in.OccurredAt}}
}

func TestCostReportSeparatesUnknownActualAndDeduplicatesCreditsAcrossSharedCalls(t *testing.T) {
	wid := kernel.NewID()
	one, two, unknown := costReportRow(t, wid, "2"), costReportRow(t, wid, "3"), costReportRow(t, wid, "")
	ledger := CostLedger{ID: kernel.NewID(), WorkspaceID: wid, UnitID: one.Event.Origin.UnitID, Kind: "generation_settle", Amount: 10}
	returned := ledger
	returned.ID, returned.Kind, returned.Amount = kernel.NewID(), "generation_refund", 3
	one.Ledgers, two.Ledgers = []CostLedger{ledger, returned}, []CostLedger{ledger, returned}
	report, err := SummarizeCosts([]CostReportRow{one, two, unknown})
	if err != nil || len(report.Totals) != 1 || report.Totals[0].KnownActual == nil || *report.Totals[0].KnownActual != "5" || report.Totals[0].UnknownCount != 1 || report.Credits.Settled != "10" || report.Credits.Returned != "3" || report.Credits.Net != "7" || report.Credits.LedgerCount != 2 {
		t.Fatal("shared join duplicated cost/Credits or unknown implied zero", report, err)
	}
	if onlyUnknown, err := SummarizeCosts([]CostReportRow{unknown}); err != nil || onlyUnknown.Totals[0].KnownActual != nil || onlyUnknown.Totals[0].CNYKnown != nil {
		t.Fatal("unknown cost reported as free", onlyUnknown, err)
	}
	grant := ledger
	grant.ID, grant.Kind = kernel.NewID(), "grant"
	one.Ledgers = []CostLedger{grant}
	if _, err := SummarizeCosts([]CostReportRow{one}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("gifted/recharged Credits entered revenue-like totals", err)
	}
}

func TestCostReportInvalidatesOldAllocationAfterCorrectionAndKeepsOriginalCurrency(t *testing.T) {
	wid := kernel.NewID()
	row := costReportRow(t, wid, "1.000000000000000001")
	allocation, err := PlanCostAllocation(row.Receipt.CostRevision, 0, []CostShare{{UnitID: row.Event.Origin.UnitID, TaskID: kernel.NewID(), Amount: "0.7"}}, "0.300000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	row.Allocation = &allocation
	report, err := SummarizeCosts([]CostReportRow{row})
	if err != nil || report.Rows[0].AllocationState != "current" || *report.Totals[0].Allocated != "0.7" || *report.Totals[0].Unallocated != "0.300000000000000001" {
		t.Fatal(report, err)
	}
	changed := row.Receipt.CostObservation
	changed.EvidenceID, changed.Actual = kernel.NewID(), costNumber("2")
	row.Receipt.CostRevision, err = PlanCostRevision([]CostRevision{row.Receipt.CostRevision}, changed, "adjustment", "invoice_correction")
	if err != nil {
		t.Fatal(err)
	}
	report, err = SummarizeCosts([]CostReportRow{row})
	if err != nil || report.Rows[0].AllocationState != "stale" || report.Totals[0].AllocationPending != 1 || *report.Totals[0].Allocated != "0" || *report.Totals[0].Unallocated != "2" {
		t.Fatal("correction silently rescaled old shares", report, err)
	}
	usd := costReportRow(t, wid, "0.000000000000000001")
	usd.Receipt.Currency = "USD"
	usd.Event.Origin.SourceKind, usd.Receipt.Event.Origin.SourceKind = "storage", "storage"
	usd.Receipt.FX = &CostFX{RateCNY: "0.000000000000000001", SourceRef: "test:finance-rate", EvidenceID: kernel.NewID(), OccurredAt: changed.OccurredAt}
	report, err = SummarizeCosts([]CostReportRow{row, usd})
	if err != nil || len(report.Totals) != 2 || len(report.ByKind) != 2 || report.Totals[1].Currency != "USD" || *report.Totals[1].KnownActual != "0.000000000000000001" || *report.Totals[1].CNYKnown != "0.000000000000000000000000000000000001" {
		t.Fatal("original currency or exact financial FX lost", report, err)
	}
}

func TestCostReportBoundsAssociatedFinancialEntries(t *testing.T) {
	wid := kernel.NewID()
	rows := []CostReportRow{costReportRow(t, wid, "1"), costReportRow(t, wid, "1")}
	for n := range rows {
		shares := make([]CostShare, 6000)
		for i := range shares {
			shares[i] = CostShare{UnitID: kernel.NewID(), TaskID: kernel.NewID(), Amount: "0"}
		}
		shares[0].Amount = "1"
		allocation, err := PlanCostAllocation(rows[n].Receipt.CostRevision, 0, shares, "0")
		if err != nil {
			t.Fatal(err)
		}
		rows[n].Allocation = &allocation
	}
	if _, err := SummarizeCosts(rows); !errors.Is(err, ErrCostReportLimit) {
		t.Fatal("row budget allowed unbounded nested shares", err)
	}
}

func TestCostReportKeepsEstimatedCurrencyAndPriceSeparateFromLaterActualEvidence(t *testing.T) {
	row := costReportRow(t, kernel.NewID(), "")
	estimated := row.Receipt
	actual := estimated.CostObservation
	actual.EvidenceID, actual.Currency, actual.State, actual.PriceRef = kernel.NewID(), "USD", "provider_reported", "test:actual-usd-price-v2"
	actual.Estimate, actual.Actual = nil, costNumber("0.3")
	revision, err := PlanCostRevision([]CostRevision{estimated.CostRevision}, actual, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	row.Receipt.ID, row.Receipt.CostRevision, row.EstimateReceipt = kernel.NewID(), revision, &estimated
	report, err := SummarizeCosts([]CostReportRow{row})
	if err != nil || len(report.Totals) != 2 || report.Totals[0].Currency != "CNY" || report.Totals[0].Estimate == nil || *report.Totals[0].Estimate != "2.5" || report.Totals[0].KnownActual != nil || report.Totals[1].Currency != "USD" || *report.Totals[1].KnownActual != "0.3" || report.Totals[1].Estimate != nil {
		t.Fatal("actual receipt erased/relabelled original estimate", report, err)
	}
	if report.Rows[0].EstimateReceipt.PriceRef != estimated.PriceRef || report.Rows[0].Receipt.PriceRef != actual.PriceRef || report.Rows[0].Receipt.Estimate != nil {
		t.Fatal("estimate provenance was rewritten into actual evidence", report.Rows[0])
	}
}

func TestCostReportRetainsAllocationWhenOnlyReconciliationEvidenceChanges(t *testing.T) {
	row := costReportRow(t, kernel.NewID(), "4")
	original := row.Receipt
	allocation, err := PlanCostAllocation(original.CostRevision, 0, []CostShare{{UnitID: row.Event.Origin.UnitID, TaskID: kernel.NewID(), Amount: "3"}}, "1")
	if err != nil {
		t.Fatal(err)
	}
	row.Allocation = &allocation
	in := original.CostObservation
	in.EvidenceID, in.State, in.Estimate = kernel.NewID(), "reconciled", nil
	row.Receipt.CostRevision, err = PlanCostRevision([]CostRevision{original.CostRevision}, in, "observation", "")
	if err != nil {
		t.Fatal(err)
	}
	row.Receipt.ID, row.EstimateReceipt = kernel.NewID(), &original
	report, err := SummarizeCosts([]CostReportRow{row})
	if err != nil || report.Rows[0].AllocationState != "current" || report.Rows[0].Allocation.CostRevision != 1 || *report.Totals[0].Allocated != "3" || *report.Totals[0].Unallocated != "1" || *report.Totals[0].Reconciled != "4" {
		t.Fatal("unchanged financial amount invalidated or rewrote original allocation", report, err)
	}
}

func TestCostReportDoesNotReactivateAllocationAfterRoundTripCorrection(t *testing.T) {
	for _, currency := range []string{"CNY", "USD"} {
		t.Run(currency, func(t *testing.T) {
			row := costReportRow(t, kernel.NewID(), "10")
			allocation, err := PlanCostAllocation(row.Receipt.CostRevision, 0, []CostShare{{UnitID: row.Event.Origin.UnitID, TaskID: kernel.NewID(), Amount: "10"}}, "0")
			if err != nil {
				t.Fatal(err)
			}
			row.Allocation = &allocation
			history := []CostRevision{row.Receipt.CostRevision}
			for _, change := range []struct{ currency, amount string }{{currency, "20"}, {"CNY", "10"}} {
				in := history[len(history)-1].CostObservation
				in.EvidenceID, in.Currency, in.Actual = kernel.NewID(), change.currency, costNumber(change.amount)
				revision, err := PlanCostRevision(history, in, "adjustment", "invoice_correction")
				if err != nil {
					t.Fatal(err)
				}
				history = append(history, revision)
			}
			row.Receipt.CostRevision, row.LastAdjustmentRevision = history[2], 3
			report, err := SummarizeCosts([]CostReportRow{row})
			if err != nil || report.Rows[0].AllocationState != "stale" || *report.Totals[0].Unallocated != "10" {
				t.Fatal("intervening economic correction was hidden by equal current total", report, err)
			}
		})
	}
}
