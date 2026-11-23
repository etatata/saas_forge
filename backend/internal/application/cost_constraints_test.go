package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/kernel"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCostDatabaseRejectsUnprovenFreeAndImmutableFactMutation(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	command := accountingCommand(f, a, proofs)
	receipt, err := costs.Record(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	err = f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		at, err := store.CostNow(context.Background())
		if err != nil {
			return err
		}
		event := receipt.Event
		event.ID = kernel.NewID()
		event.Origin.Component = "unproven_free"
		event.CreatedAt = at
		if err := store.InsertCostEvent(context.Background(), event); err != nil {
			return err
		}
		bad := receipt
		bad.ID = kernel.NewID()
		bad.Event = event
		bad.EvidenceID = kernel.NewID()
		bad.State = "provider_reported"
		amount := "0"
		bad.Actual = &amount
		bad.FreeConfirmed = false
		bad.RecordedAt = at
		return store.AppendCostReceipt(context.Background(), bad, 0)
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23514" {
		t.Fatal("database did not reject unproven zero at the monetary constraint", err)
	}
	mutations := []string{
		`UPDATE billing_cost_events SET provider='changed'`,
		`DELETE FROM billing_cost_events`,
		`UPDATE billing_cost_revisions SET estimated_amount=0`,
		`DELETE FROM billing_cost_actions`,
		`UPDATE billing_cost_heads SET revision=revision-1`,
		`DELETE FROM billing_cost_heads`,
		`TRUNCATE billing_cost_events CASCADE`,
		`TRUNCATE billing_cost_revisions CASCADE`,
		`TRUNCATE billing_cost_heads CASCADE`,
	}
	for _, query := range mutations {
		if _, err := f.db.Exec(query); err == nil {
			t.Fatal("financial history mutation accepted", query)
		}
	}
	var events, revisions int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_cost_events),(SELECT count(*) FROM billing_cost_revisions)`).Scan(&events, &revisions); err != nil || events != 1 || revisions != 1 {
		t.Fatal("rejected statements changed financial history", events, revisions, err)
	}
}

func TestCostAllocationWriteFailureRollsBackSharesAndHead(t *testing.T) {
	f, a, costs, proofs := accountingFixture(t)
	ctx := context.Background()
	command := accountingCommand(f, a, proofs)
	p := proofs[command.EvidenceID]
	amount := "3.4"
	p.State, p.Actual = "provider_reported", &amount
	proofs[command.EvidenceID] = p
	receipt, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	var task string
	if err := f.db.QueryRow(`SELECT video_task_id::text FROM workflow_runs WHERE id=$1`, a.RunID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	in := billing.CostAllocationCommand{WorkspaceID: f.wid, EventID: receipt.Event.ID, ActionID: kernel.NewID(), EvidenceID: kernel.NewID(), ExpectedCostRevision: 1}
	cfg := costs.config
	cfg.AllocationProof = func(context.Context, *sql.Tx, billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error) {
		return billing.VerifiedCostAllocation{EvidenceID: in.EvidenceID, CostRevision: 1, Shares: []billing.CostShare{{UnitID: a.UnitID, TaskID: task, Amount: "3"}}, Unallocated: "0.4", ReasonCode: "initial"}, nil
	}
	costs, err = NewCostAccounting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION cost_allocation_fault() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_ALLOCATION_ACTION_FAILURE';END$$;CREATE TRIGGER cost_allocation_fault BEFORE INSERT ON billing_cost_allocation_actions FOR EACH ROW EXECUTE FUNCTION cost_allocation_fault()`); err != nil {
		t.Fatal(err)
	}
	if _, err := costs.Allocate(ctx, in); err == nil {
		t.Fatal("allocation action fault ignored")
	}
	var allocations, shares, heads int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_cost_allocations),(SELECT count(*) FROM billing_cost_allocation_shares),(SELECT count(*) FROM billing_cost_allocation_heads)`).Scan(&allocations, &shares, &heads); err != nil || allocations != 0 || shares != 0 || heads != 0 {
		t.Fatal("allocation failure partially committed", allocations, shares, heads, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION cost_allocation_fault() CASCADE`); err != nil {
		t.Fatal(err)
	}
	first, err := costs.Allocate(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`UPDATE billing_cost_allocation_shares SET amount=0`, `DELETE FROM billing_cost_allocations`, `DELETE FROM billing_cost_allocation_heads`, `TRUNCATE billing_cost_allocations CASCADE`} {
		if _, err := f.db.Exec(query); err == nil {
			t.Fatal("allocation history mutation accepted", query)
		}
	}
	if replay, err := costs.Allocate(ctx, in); err != nil || replay.ID != first.ID {
		t.Fatal("failed mutation lost immutable allocation", replay, err)
	}
}
