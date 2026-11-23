package application

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func confirmCostTask(t *testing.T, f admissionFixture, task, key string) (unit, run string) {
	t.Helper()
	ctx := context.Background()
	var intent creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		intent, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: task, Stage: "production", Key: key})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var tier string
	if err := f.db.QueryRow(`SELECT tier_id::text FROM platform_capability_tier_versions WHERE state='published' ORDER BY created_at,id LIMIT 1`).Scan(&tier); err != nil {
		t.Fatal(err)
	}
	quote := QuoteRequest{ID: key, WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: tier, Quantity: "1"}
	if _, err := f.service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, key); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT billing_unit_id::text,id::text FROM workflow_runs WHERE workspace_id=$1 AND video_task_id=$2`, f.wid, task).Scan(&unit, &run); err != nil {
		t.Fatal(err)
	}
	return unit, run
}

func TestCostSharedBatchKeepsOneExpenseAndZeroCostVariantParticipants(t *testing.T) {
	f, parent, intent := variantFixture(t)
	ctx := context.Background()
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	actor, err := catalogtest.Admin(ctx, f.db, "shared-cost-price@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true}); err != nil {
		t.Fatal(err)
	}
	variants, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "cost-variants", VariantKeys: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "shared-cost-gift", 100); err != nil {
		t.Fatal(err)
	}
	parentUnit, parentRun := confirmCostTask(t, f, parent.VideoTaskID, "shared-cost-parent")
	leases := workflowstore.NewLeases(f.transactions)
	root, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found || root.RunID != parentRun {
		t.Fatal(found, err)
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), root.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			_, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "shared-provider-call", Kind: "provider_fixture", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	in := ai.AttemptInput{WorkspaceID: f.wid, RunID: parentRun, UnitID: parentUnit, Number: 1}
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_jobs WHERE run_id=$1 AND kind='provider_fixture'`, parentRun).Scan(&in.JobID); err != nil {
		t.Fatal(err)
	}
	s := &in.Selection
	if err := f.db.QueryRow(`SELECT c.id::text,c.published_version_id::text,c.code,t.id::text,t.published_version_id::text,a.id::text,a.published_version_id::text,r.id::text,r.published_version_id::text,a.provider,a.model,v.account_ref,v.region FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id JOIN platform_routes r ON r.tier_id=t.id JOIN platform_route_versions v ON v.id=r.published_version_id JOIN platform_model_tier_assignments a ON a.id=v.assignment_id WHERE c.code='video.image_to_video'`).Scan(&s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode, &s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID, &s.RouteID, &s.RouteVersionID, &s.Provider, &s.Model, &s.AccountRef, &s.Region); err != nil {
		t.Fatal(err)
	}
	a, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	firstUnit, _ := confirmCostTask(t, f, variants.Tasks[0].ID, "shared-cost-first")
	secondUnit, _ := confirmCostTask(t, f, variants.Tasks[1].ID, "shared-cost-second")
	proofs := map[string]billing.CostObservation{}
	allocations := map[string]billing.VerifiedCostAllocation{}
	costs, err := NewCostAccounting(CostAccountingConfig{Transactions: f.transactions, PolicyRef: "test:shared-cost-policy", AIProof: func(_ context.Context, _ *sql.Tx, in billing.CostCommand) (billing.CostObservation, error) {
		return proofs[in.EvidenceID], nil
	}, AllocationProof: func(_ context.Context, _ *sql.Tx, in billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error) {
		return allocations[in.EvidenceID], nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, free := range []bool{false, true} {
		command := accountingCommand(f, a, proofs)
		p := proofs[command.EvidenceID]
		actual := "3"
		component := "generation"
		if free {
			actual = "0"
			component = "free_preview"
		}
		p.Actual, p.State, p.FreeConfirmed = &actual, "provider_reported", free
		proofs[command.EvidenceID] = p
		command.Component = component
		receipt, err := costs.Record(ctx, command)
		if err != nil {
			t.Fatal(err)
		}
		share1, share2, remainder := "1", "1.5", "0.5"
		if free {
			share1, share2, remainder = "0", "0", "0"
		}
		request := billing.CostAllocationCommand{WorkspaceID: f.wid, EventID: receipt.Event.ID, ActionID: kernel.NewID(), EvidenceID: kernel.NewID(), ExpectedCostRevision: 1}
		allocations[request.EvidenceID] = billing.VerifiedCostAllocation{EvidenceID: request.EvidenceID, CostRevision: 1, Shares: []billing.CostShare{{UnitID: firstUnit, TaskID: variants.Tasks[0].ID, Amount: share1}, {UnitID: secondUnit, TaskID: variants.Tasks[1].ID, Amount: share2}}, Unallocated: remainder, ReasonCode: "initial"}
		if _, err := costs.Allocate(ctx, request); err != nil {
			t.Fatal("actual variant source ownership rejected", err)
		}
	}
	report := readAccountingReport(t, f)
	if len(report.Rows) != 2 || *report.Totals[0].KnownActual != "3" || *report.Totals[0].Allocated != "2.5" || *report.Totals[0].Unallocated != "0.5" || report.Credits.Settled != "0" {
		t.Fatal("shared allocation duplicated cost or invented gift income", report)
	}
	for _, row := range report.Rows {
		if row.AllocationState != "current" || row.Allocation == nil || len(row.Allocation.Shares) != 2 {
			t.Fatal("free/shared participant identity lost", row)
		}
	}
	var attempts, events, shares int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM billing_cost_events),(SELECT count(*) FROM billing_cost_allocation_shares)`).Scan(&attempts, &events, &shares); err != nil || attempts != 1 || events != 2 || shares != 4 {
		t.Fatal("cost components or participants duplicated the provider call", attempts, events, shares, err)
	}

	for i, unit := range []string{firstUnit, secondUnit} {
		var key, posting string
		if err := f.db.QueryRow(`SELECT business_key FROM billing_reservations WHERE workspace_id=$1 AND billing_unit_id=$2`, f.wid, unit).Scan(&key); err != nil {
			t.Fatal(err)
		}
		if err := f.service.billing.Settle(ctx, f.session, f.wid, key, int64(i+1)); err != nil {
			t.Fatal(err)
		}
		if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE business_key=$1`, key+":settle").Scan(&posting); err != nil {
			t.Fatal(err)
		}
		for _, row := range report.Rows {
			if err := costs.LinkLedger(ctx, billing.CostLedgerLink{WorkspaceID: f.wid, EventID: row.Event.ID, UnitID: unit, LedgerID: posting}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var asOf time.Time
	if err := f.db.QueryRow(`SELECT clock_timestamp()`).Scan(&asOf); err != nil {
		t.Fatal(err)
	}
	both := readTaskAccountingReport(t, f, asOf, []string{variants.Tasks[0].ID, variants.Tasks[1].ID}, []string{firstUnit, secondUnit})
	if len(both.Rows) != 2 || *both.Totals[0].KnownActual != "3" || both.Credits.Settled != "3" || both.Credits.LedgerCount != 2 {
		t.Fatal("joint cohort repeated a shared expense or a settlement", both)
	}
	first := readTaskAccountingReport(t, f, asOf, []string{variants.Tasks[0].ID}, []string{firstUnit})
	if len(first.Rows) != 2 || *first.Totals[0].KnownActual != "3" || first.Credits.Settled != "1" || first.Credits.LedgerCount != 1 {
		t.Fatal("filtered cohort lost the original shared expense or included another variant's settlement", first)
	}
}
