package application

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/migrations"
)

func migrationsBeforeAttempts(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "0060_" {
			continue
		}
		b, err := fs.ReadFile(migrations.Files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = &fstest.MapFile{Data: b}
	}
	return out
}
func TestAttemptMigrationPreservesOldIdentityWithoutInventingCalls(t *testing.T) {
	f, req, _, _ := confirmationFixture(t, migrationsBeforeAttempts(t))
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "before-attempts", 100); err != nil {
		t.Fatal(err)
	}
	if err := seedHistoricalConfirmation(ctx, f, req.ID, "before-attempts"); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		t.Helper()
		facts := map[string]string{}
		for _, table := range []string{"creation_requests", "creation_video_tasks", "creation_confirmations", "workflow_runs", "workflow_jobs", "billing_units"} {
			var raw string
			if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x)-ARRAY['execution_scope_id','execution_cycle','outcome_revision','funding_kind','repair_id','normal_task_id'] ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			facts[table] = raw
		}
		return facts
	}
	before := snapshot()
	if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	for table, after := range snapshot() {
		if before[table] != after {
			t.Fatalf("attempt migration changed existing %s identity", table)
		}
	}
	var attempts, external int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_attempt_external_ids)`).Scan(&attempts, &external); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 || external != 0 {
		t.Fatal("local/queued history acquired fabricated provider calls")
	}
	if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
		t.Fatal("migration replay", err)
	}
}
