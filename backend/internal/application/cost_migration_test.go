package application

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/migrations"
)

func beforeCostAccounting(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0070_" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	return out
}
func TestCostMigrationPreservesHistoricalAttemptsAndCreditsWithoutInventingCosts(t *testing.T) {
	f, in := attemptFixture(t, beforeCostAccounting(t))
	a, err := prepareHistoricalAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	var ledger, attempts int
	var available, reserved int64
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM ai_attempts),available,reserved FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&ledger, &attempts, &available, &reserved); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 2; n++ {
		if err := database.Migrate(context.Background(), f.db, migrations.Files); err != nil {
			t.Fatal(err)
		}
	}
	var afterLedger, afterAttempts, costs int
	var afterAvailable, afterReserved int64
	var key, unit string
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM billing_cost_events),w.available,w.reserved,a.provider_request_key::text,a.billing_unit_id::text FROM billing_wallets w JOIN ai_attempts a ON a.workspace_id=w.workspace_id WHERE w.workspace_id=$1 AND a.id=$2`, f.wid, a.ID).Scan(&afterLedger, &afterAttempts, &costs, &afterAvailable, &afterReserved, &key, &unit); err != nil || afterLedger != ledger || afterAttempts != attempts || costs != 0 || afterAvailable != available || afterReserved != reserved || key != a.ProviderRequestKey || unit != a.UnitID {
		t.Fatal("upgrade changed original financial/execution facts or guessed costs", err)
	}
	for _, view := range []string{"workflow_cost_target_facts", "creation_cost_task_facts"} {
		var updatable string
		if err := f.db.QueryRow(`SELECT is_updatable FROM information_schema.views WHERE table_schema=current_schema() AND table_name=$1`, view).Scan(&updatable); err != nil || updatable != "NO" {
			t.Fatal("cost ownership projection became a write path", view, updatable, err)
		}
	}
}
