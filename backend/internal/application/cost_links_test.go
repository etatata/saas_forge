package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestCostLinksDeduplicateOriginalCreditsAndRetainFailedAttemptCostAfterReturn(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	ctx := context.Background()
	retryInput := a.AttemptInput
	retryInput.Number++
	retry, err := prepareAttempt(f, retryInput)
	if err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	job, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found || job.JobID != a.JobID {
		t.Fatal("cost failure fixture did not claim original job", found, err)
	}
	if _, err := leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	command := accountingCommand(f, a, proofs)
	p := proofs[command.EvidenceID]
	amount := "3.4"
	p.Actual, p.State = &amount, "provider_reported"
	proofs[command.EvidenceID] = p
	one, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal("failed execution discarded verified cost", err)
	}
	command2 := accountingCommand(f, retry, proofs)
	p2 := proofs[command2.EvidenceID]
	amount2 := "1.2"
	p2.Actual, p2.State = &amount2, "provider_reported"
	proofs[command2.EvidenceID] = p2
	two, err := costs.Record(ctx, command2)
	if err != nil {
		t.Fatal(err)
	}
	var reservationKey string
	if err := f.db.QueryRow(`SELECT business_key FROM billing_reservations WHERE workspace_id=$1 AND billing_unit_id=$2`, f.wid, a.UnitID).Scan(&reservationKey); err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Settle(ctx, f.session, f.wid, reservationKey, 5); err != nil {
		t.Fatal(err)
	}
	var charged string
	if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE business_key=$1`, reservationKey+":settle").Scan(&charged); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{one.Event.ID, two.Event.ID} {
		link := billing.CostLedgerLink{WorkspaceID: f.wid, EventID: event, UnitID: a.UnitID, LedgerID: charged}
		for n := 0; n < 2; n++ {
			if err := costs.LinkLedger(ctx, link); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.service.billing.Refund(ctx, f.session, f.wid, reservationKey, 2); err != nil {
		t.Fatal(err)
	}
	var refunded string
	if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE business_key=$1`, reservationKey+":refund").Scan(&refunded); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{one.Event.ID, two.Event.ID} {
		if err := costs.LinkLedger(ctx, billing.CostLedgerLink{WorkspaceID: f.wid, EventID: event, UnitID: a.UnitID, LedgerID: refunded}); err != nil {
			t.Fatal(err)
		}
	}
	report := readAccountingReport(t, f)
	if len(report.Rows) != 2 || report.Totals[0].KnownActual == nil || *report.Totals[0].KnownActual != "4.6" || report.Credits.Settled != "5" || report.Credits.Returned != "2" || report.Credits.Net != "3" || report.Credits.LedgerCount != 2 {
		t.Fatal("cost erased by return or many-to-many links multiplied Credits", report)
	}
	if err := costs.LinkLedger(ctx, billing.CostLedgerLink{WorkspaceID: f.wid, EventID: one.Event.ID, UnitID: kernel.NewID(), LedgerID: charged}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("wrong billing unit linked", err)
	}
}

func TestCostAccountingNonAISourceUsesRegisteredProofAndCreatesNoAttempt(t *testing.T) {
	f, quote, _, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "operating-cost-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "operating-cost-confirm"); err != nil {
		t.Fatal(err)
	}
	var operation, unit string
	if err := f.db.QueryRow(`SELECT j.id::text,r.billing_unit_id::text FROM workflow_jobs j JOIN workflow_runs r ON r.id=j.run_id`).Scan(&operation, &unit); err != nil {
		t.Fatal(err)
	}
	id := kernel.NewID()
	estimate := "0.01"
	cfg := CostAccountingConfig{Transactions: f.transactions, PolicyRef: "test:operating-estimate-v1", Operations: map[string]func(context.Context, *sql.Tx, billing.CostCommand) (billing.VerifiedCost, error){"media": func(_ context.Context, _ *sql.Tx, in billing.CostCommand) (billing.VerifiedCost, error) {
		if in.SourceID != operation || in.EvidenceID != id || in.WorkspaceID != f.wid {
			return billing.VerifiedCost{}, kernel.ErrNotFound
		}
		return billing.VerifiedCost{Origin: billing.CostOrigin{WorkspaceID: f.wid, SourceKind: "media", SourceID: operation, UnitID: unit, Provider: "local", AccountRef: "test-media", Region: "local", RequestKey: operation, Component: in.Component, OccurredAt: f.now()}, CostObservation: billing.CostObservation{Currency: "CNY", State: "unknown", Estimate: &estimate, Unit: "job", PriceRef: "test:local-estimate", EvidenceID: id, SourceRef: "test:operation-estimate", OccurredAt: f.now()}}, nil
	}}}
	costs, err := NewCostAccounting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := costs.Record(ctx, billing.CostCommand{WorkspaceID: f.wid, SourceKind: "media", SourceID: operation, Component: "cpu", ActionID: kernel.NewID(), EvidenceID: id, Kind: "observation"}); err != nil {
		t.Fatal(err)
	}
	var attempts int
	if err := f.db.QueryRow(`SELECT count(*) FROM ai_attempts`).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatal("local media cost fabricated AI usage", attempts, err)
	}
	report := readAccountingReport(t, f)
	if len(report.ByKind) != 1 || report.ByKind[0].SourceKind != "media" || report.Totals[0].KnownActual != nil || *report.Totals[0].Estimate != "0.01" {
		t.Fatal(report)
	}
}
