package application

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

func accountingFixture(t *testing.T) (admissionFixture, ai.Attempt, *CostAccounting, map[string]billing.CostObservation) {
	t.Helper()
	f, input := attemptFixture(t)
	a, err := prepareAttempt(f, input)
	if err != nil {
		t.Fatal(err)
	}
	proofs := map[string]billing.CostObservation{}
	service, err := NewCostAccounting(CostAccountingConfig{Transactions: f.transactions, PolicyRef: "test:cost-policy-v1", AIProof: func(_ context.Context, _ *sql.Tx, in billing.CostCommand) (billing.CostObservation, error) {
		v, found := proofs[in.EvidenceID]
		if !found {
			return billing.CostObservation{}, kernel.ErrNotFound
		}
		return v, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return f, a, service, proofs
}
func accountingCommand(f admissionFixture, a ai.Attempt, proofs map[string]billing.CostObservation) billing.CostCommand {
	amount := "2.5"
	id := kernel.NewID()
	proofs[id] = billing.CostObservation{Currency: "CNY", State: "unknown", Estimate: &amount, Unit: "second", PriceRef: "test:price-v1", SourceRef: "test:provider-response", EvidenceID: id, OccurredAt: f.now()}
	return billing.CostCommand{WorkspaceID: f.wid, SourceKind: "ai", SourceID: a.ID, Component: "generation", EvidenceID: id, ActionID: kernel.NewID(), Kind: "observation"}
}
func TestCostAccountingPersistsUnknownAndBindsLaterExternalIdentityWithoutSecondEvent(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	ctx := context.Background()
	command := accountingCommand(f, a, proofs)
	originalCommand := command
	one, err := costs.Record(ctx, command)
	if err != nil || one.Actual != nil {
		t.Fatal("unknown cost not preserved", one, err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := ai.RecordExternalIdentityTx(ctx, aistore.New(tx), f.wid, a.ID, "test:provider-cost-job", f.now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	again, err := costs.Record(ctx, command)
	if err != nil || again.ID != one.ID || again.Event.ID != one.Event.ID {
		t.Fatal("later external identity duplicated original cost", again, err)
	}
	actual := "3.4"
	observation := proofs[command.EvidenceID]
	observation.EvidenceID, observation.State, observation.Actual = kernel.NewID(), "provider_reported", &actual
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision = observation.EvidenceID, kernel.NewID(), 1
	two, err := costs.Record(ctx, command)
	if err != nil || two.Event.ID != one.Event.ID || two.Revision != 2 || *two.Actual != actual {
		t.Fatal("reported cost lost unknown history", two, err)
	}
	corrected := "2.9"
	observation.EvidenceID, observation.Actual = kernel.NewID(), &corrected
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision, command.Kind, command.ReasonCode = observation.EvidenceID, kernel.NewID(), 2, "adjustment", "invoice_correction"
	three, err := costs.Record(ctx, command)
	if err != nil || three.Delta == nil || *three.Delta != "-0.5" || *one.Estimate != "2.5" {
		t.Fatal("correction overwrote prior cost", three, err)
	}
	var events, revisions, aliases, adjustments int
	var original sql.NullString
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_cost_events),(SELECT count(*) FROM billing_cost_revisions),(SELECT count(*) FROM billing_cost_external_ids),(SELECT count(*) FROM billing_cost_revisions WHERE kind='adjustment'),(SELECT actual_amount::text FROM billing_cost_revisions WHERE revision=1)`).Scan(&events, &revisions, &aliases, &adjustments, &original); err != nil || events != 1 || revisions != 3 || aliases != 1 || adjustments != 1 || original.Valid {
		t.Fatal("costs duplicated or unknown became free", events, revisions, aliases, adjustments, original, err)
	}
	cfg := costs.config
	cfg.PolicyRef = "test:cost-policy-v2"
	upgraded, err := NewCostAccounting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := upgraded.Record(ctx, originalCommand); err != nil || replay.ID != one.ID || replay.PolicyRef != one.PolicyRef {
		t.Fatal("producer policy upgrade lost original verified receipt", replay, err)
	}
	observation.EvidenceID, observation.State = kernel.NewID(), "reconciled"
	proofs[observation.EvidenceID] = observation
	command.EvidenceID, command.ActionID, command.ExpectedRevision, command.Kind, command.ReasonCode = observation.EvidenceID, kernel.NewID(), 3, "observation", ""
	four, err := upgraded.Record(ctx, command)
	if err != nil || four.Revision != 4 || four.PolicyRef != cfg.PolicyRef || four.State != "reconciled" || *four.Actual != corrected {
		t.Fatal("new reconciliation lost its current policy or changed original amount", four, err)
	}
}

func TestCostAccountingTransactionFailureRollsBackIdentityRevisionAndAlias(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	command := accountingCommand(f, a, proofs)
	if err := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		_, err := ai.RecordExternalIdentityTx(context.Background(), aistore.New(tx), f.wid, a.ID, "test:cost-rollback-provider-job", f.now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION cost_write_fault() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_COST_ACTION_FAILURE';END$$;CREATE TRIGGER cost_write_fault BEFORE INSERT ON billing_cost_actions FOR EACH ROW EXECUTE FUNCTION cost_write_fault()`); err != nil {
		t.Fatal(err)
	}
	if _, err := costs.Record(context.Background(), command); err == nil {
		t.Fatal("cost action failure ignored")
	}
	var events, revisions, aliases int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_cost_events),(SELECT count(*) FROM billing_cost_revisions),(SELECT count(*) FROM billing_cost_external_ids)`).Scan(&events, &revisions, &aliases); err != nil || events != 0 || revisions != 0 || aliases != 0 {
		t.Fatal("cost transaction partially committed", events, revisions, aliases, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION cost_write_fault() CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := costs.Record(context.Background(), command); err != nil {
		t.Fatal("rolled back action could not resume", err)
	}
}

func TestCostAccountingConcurrentEvidenceRecordsOnceAndRejectsWrongSource(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	command := accountingCommand(f, a, proofs)
	var wg sync.WaitGroup
	out := make(chan billing.CostReceipt, 2)
	errorsOut := make(chan error, 2)
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := costs.Record(context.Background(), command)
			out <- r
			errorsOut <- err
		}()
	}
	wg.Wait()
	first, second := <-out, <-out
	for n := 0; n < 2; n++ {
		if err := <-errorsOut; err != nil {
			t.Fatal(err)
		}
	}
	if first.ID != second.ID || first.Event.ID != second.Event.ID {
		t.Fatal("concurrent evidence duplicated cost")
	}
	command.ActionID, command.WorkspaceID = kernel.NewID(), kernel.NewID()
	if _, err := costs.Record(context.Background(), command); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("foreign attempt accepted", err)
	}
}
