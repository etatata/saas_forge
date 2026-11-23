package application

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/migrations"
)

func TestTaskOutcomeMigrationPreservesUnmappedLegacyHistory(t *testing.T) {
	source := fstest.MapFS{}
	entries, e := fs.ReadDir(migrations.Files, ".")
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.Name() >= "0067_" {
			continue
		}
		b, e := fs.ReadFile(migrations.Files, entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		source[entry.Name()] = &fstest.MapFile{Data: b}
	}
	f, q, a, _ := confirmationFixture(t, source)
	ctx := context.Background()
	if e := f.service.billing.Grant(ctx, f.session, f.wid, "legacy-outcome-grant", 100); e != nil {
		t.Fatal(e)
	}
	if e := seedHistoricalConfirmation(ctx, f, q.ID, "legacy-outcome-confirm"); e != nil {
		t.Fatal(e)
	}
	snapshot := func() string {
		var b string
		if e := f.db.QueryRow(`SELECT jsonb_agg(to_jsonb(t)-ARRAY['execution_scope_id','execution_cycle','outcome_revision'])::text FROM creation_video_tasks t`).Scan(&b); e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := snapshot()
	if e := database.Migrate(ctx, f.db, migrations.Files); e != nil {
		t.Fatal(e)
	}
	if snapshot() != before {
		t.Fatal("migration changed legacy task facts")
	}
	out := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{})
	if out.Status != "queued" || out.ScopeID != "" || out.Revision != 0 {
		t.Fatal("unmapped legacy acquired invented execution", out)
	}
	var count int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_task_execution_scopes)+(SELECT count(*) FROM creation_task_final_outputs)+(SELECT count(*) FROM creation_task_outcome_events)`).Scan(&count); e != nil || count != 0 {
		t.Fatal("migration invented outcome facts", count, e)
	}
	if e := database.Migrate(ctx, f.db, migrations.Files); e != nil {
		t.Fatal("migration replay", e)
	}
}
