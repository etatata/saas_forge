package application

import (
	"context"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestCostReportPreservesEstimateCurrencyPriceAndSourceAfterActualBill(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	ctx := context.Background()
	command := accountingCommand(f, a, proofs)
	estimated, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	p := proofs[command.EvidenceID]
	amount := "0.3"
	p.EvidenceID, p.State, p.Currency, p.PriceRef, p.SourceRef = kernel.NewID(), "provider_reported", "USD", "test:actual-usd-price-v2", "test:later-invoice"
	p.Actual, p.Estimate = &amount, nil
	proofs[p.EvidenceID] = p
	command.ActionID, command.EvidenceID, command.ExpectedRevision = kernel.NewID(), p.EvidenceID, 1
	actual, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	report := readAccountingReport(t, f)
	if len(report.Rows) != 1 || report.Rows[0].EstimateReceipt == nil || report.Rows[0].EstimateReceipt.ID != estimated.ID || report.Rows[0].Receipt.ID != actual.ID || report.Rows[0].Receipt.Estimate != nil || report.Rows[0].EstimateReceipt.PriceRef == report.Rows[0].Receipt.PriceRef {
		t.Fatal("estimate provenance was erased or overwritten by actual bill", report)
	}
	if len(report.Totals) != 2 || report.Totals[0].Currency != "CNY" || *report.Totals[0].Estimate != "2.5" || report.Totals[0].KnownActual != nil || report.Totals[1].Currency != "USD" || *report.Totals[1].KnownActual != "0.3" || report.Totals[1].Estimate != nil || report.Totals[1].CNYKnown != nil || report.Totals[1].FXUnknownCount != 1 {
		t.Fatal("original currencies or missing FX were fabricated", report)
	}
}
