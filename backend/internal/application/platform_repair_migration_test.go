package application

import (
	"context"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/migrations"
)

func TestPlatformRepairRunMigrationPreservesNonemptyQuoteHistory(t *testing.T) {
	beforeSchema := fstest.MapFS{}
	entries, e := fs.ReadDir(migrations.Files, ".")
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.Name() >= "0100_" {
			continue
		}
		raw, e := fs.ReadFile(migrations.Files, entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		beforeSchema[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	f, req, _, _ := confirmationFixture(t, beforeSchema)
	ctx := context.Background()
	if e = f.service.billing.Grant(ctx, f.session, f.wid, "repair-migration-history", 100); e != nil {
		t.Fatal(e)
	}
	if e = seedHistoricalConfirmation(ctx, f, req.ID, "repair-migration-history"); e != nil {
		t.Fatal(e)
	}
	snapshot := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, table := range []string{"workflow_runs", "workflow_jobs", "workflow_outbox", "creation_confirmations", "billing_units", "billing_wallets", "billing_ledger", "creation_video_tasks", "creation_task_events"} {
			var raw string
			if e := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x)-ARRAY['funding_kind','repair_id','normal_task_id'] ORDER BY to_jsonb(x)->>'id'),'[]')::text FROM ` + table + ` x`).Scan(&raw); e != nil {
				t.Fatal(e)
			}
			out[table] = raw
		}
		return out
	}
	before := snapshot()
	if e = database.Migrate(ctx, f.db, migrations.Files); e != nil {
		t.Fatal(e)
	}
	if after := snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatal("repair migration rewrote historical execution or financial facts")
	}
	var runs, invalid, invented int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM workflow_runs WHERE funding_kind<>'quote' OR repair_id IS NOT NULL OR normal_task_id IS DISTINCT FROM video_task_id),(SELECT count(*) FROM workflow_platform_repair_commands)+(SELECT count(*) FROM creation_task_repair_origins)+(SELECT count(*) FROM ops_platform_repair_requests)`).Scan(&runs, &invalid, &invented); e != nil || runs < 1 || invalid != 0 || invented != 0 {
		t.Fatal("repair migration invented authority or changed proven quote identity", runs, invalid, invented, e)
	}
	if e = database.Migrate(ctx, f.db, migrations.Files); e != nil {
		t.Fatal("migration replay", e)
	}
}
