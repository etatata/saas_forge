package application

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/migrations"
)

func migrationsBeforeDAG(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "0061_" {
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
func TestDAGMigrationKeepsLegacyJobsAndDoesNotInventGraphs(t *testing.T) {
	f, req, _, _ := confirmationFixture(t, migrationsBeforeDAG(t))
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "dag-migration", 100); err != nil {
		t.Fatal(err)
	}
	if err := seedHistoricalConfirmation(ctx, f, req.ID, "dag-migration"); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := f.db.QueryRow(`SELECT jsonb_build_object('runs',(SELECT jsonb_agg(to_jsonb(r)-ARRAY['funding_kind','repair_id','normal_task_id'] ORDER BY id) FROM workflow_runs r),'jobs',(SELECT jsonb_agg(to_jsonb(j) ORDER BY id) FROM workflow_jobs j),'outbox',(SELECT jsonb_agg(to_jsonb(o) ORDER BY id) FROM workflow_outbox o))::text`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var after string
	var graphs int
	if err := f.db.QueryRow(`SELECT jsonb_build_object('runs',(SELECT jsonb_agg(to_jsonb(r)-ARRAY['funding_kind','repair_id','normal_task_id'] ORDER BY id) FROM workflow_runs r),'jobs',(SELECT jsonb_agg(to_jsonb(j) ORDER BY id) FROM workflow_jobs j),'outbox',(SELECT jsonb_agg(to_jsonb(o) ORDER BY id) FROM workflow_outbox o))::text,(SELECT count(*) FROM workflow_dags)`).Scan(&after, &graphs); err != nil {
		t.Fatal(err)
	}
	if before != after || graphs != 0 {
		t.Fatal("DAG migration changed old execution identities or invented scopes")
	}
	if _, found, err := workflowstore.NewLeases(f.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second); err != nil || !found {
		t.Fatal("legacy unbound job no longer claimable", found, err)
	}
}
