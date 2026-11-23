package billing_test

import (
	"context"
	"database/sql"
	"testing"

	"dianying.local/backend/internal/billing"
	costs "dianying.local/backend/internal/billing/readmodel/costs"
)

func TestTaskUnitSettlementStatesFollowActualAllocations(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "task-state-source", 100); err != nil {
		t.Fatal(err)
	}
	newQuote := func(id string, confirm bool) costs.TaskCostUnit {
		t.Helper()
		lines := []billing.QuoteLineSpec{priceLine("video", "10", "1", "1")}
		if _, err := f.s.CreateQuoteWithSpec(ctx, f.session, f.wid, billing.QuoteSpec{ID: id, Lines: lines}); err != nil {
			t.Fatal(err)
		}
		if confirm {
			if err := f.s.ConfirmQuote(ctx, f.session, f.wid, id); err != nil {
				t.Fatal(err)
			}
		}
		unit := costs.TaskCostUnit{WorkspaceID: f.wid}
		if err := f.db.QueryRow(`SELECT id::text FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, f.wid, "quote:"+id).Scan(&unit.UnitID); err != nil {
			t.Fatal(err)
		}
		return unit
	}
	fullyReturned := newQuote("state-full-return", true)
	partlyReturned := newQuote("state-partial-return", true)
	released := newQuote("state-release", true)
	draft := newQuote("state-draft", false)
	units := []costs.TaskCostUnit{fullyReturned, partlyReturned, released, draft}
	check := func(full, partial, empty string) {
		t.Helper()
		err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			got, err := costs.NewCostQueries(tx).TaskUnitSettlementStates(ctx, units)
			if err != nil {
				return err
			}
			if len(got) != 3 || got[fullyReturned.UnitID] != full || got[partlyReturned.UnitID] != partial || got[released.UnitID] != empty {
				t.Fatalf("expected %s/%s/%s and no draft settlement, got %v", full, partial, empty, got)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check("open", "open", "open")
	if err := f.s.Settle(ctx, f.session, f.wid, "quote:state-full-return", 10); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "quote:state-partial-return", 5); err != nil {
		t.Fatal(err)
	}
	check("settled", "open", "open")
	if err := f.s.Refund(ctx, f.session, f.wid, "quote:state-full-return", 10); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Refund(ctx, f.session, f.wid, "quote:state-partial-return", 2); err != nil {
		t.Fatal(err)
	}
	check("refunded", "open", "open")
	if err := f.s.Release(ctx, f.session, f.wid, "quote:state-partial-return", 5); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "quote:state-release", 10); err != nil {
		t.Fatal(err)
	}
	check("refunded", "settled", "released")
}
