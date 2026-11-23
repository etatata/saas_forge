package application

import (
	"context"
	"database/sql"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/migrations"
)

func workVersionPreviousSchema(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "0062_" {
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

// Historical preservation tests end at the migration they describe. The
// target must exist so a typo cannot silently turn an upgrade into a no-op.
func workMigrationSchemaThrough(t *testing.T, target string) fs.FS {
	t.Helper()
	if info, err := fs.Stat(migrations.Files, target); err != nil || info.IsDir() {
		t.Fatalf("migration target %s is absent or invalid: %v", target, err)
	}
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() > target {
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

func workVersionGraphFixture(t *testing.T, sources ...fs.FS) (admissionFixture, workflow.DAG) {
	t.Helper()
	f, quote, _, _ := confirmationFixture(t, sources...)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "work-version-fixture", 100); err != nil {
		t.Fatal(err)
	}
	confirm := func() error {
		return f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "work-version-fixture")
	}
	if len(sources) > 0 {
		confirm = func() error { return seedHistoricalConfirmation(ctx, f, quote.ID, "work-version-fixture") }
	}
	if err := confirm(); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	var g workflow.DAG
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var err error
			g, err = workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f, g
}

// Metadata-only fixture: this establishes a ready identity fact, not actual
// decoded bytes or a rendered/technically completed video.
func workMetadataFileFixture(t *testing.T, f admissionFixture) (string, string) {
	t.Helper()
	file, version := identity.NewID(), identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic metadata fixture',clock_timestamp())`, file, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"video","contentType":"video/mp4","width":64,"height":64,"durationSeconds":1,"streams":1}','dev-media-v1',clock_timestamp())`, version, f.wid, file, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	return file, version
}

func workLegacySnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{"files", "file_versions", "file_replicas", "creation_requests", "creation_request_bodies", "creation_video_tasks", "creation_task_events", "workflow_runs", "workflow_jobs", "workflow_job_results", "workflow_outbox", "workflow_dags", "workflow_dag_nodes", "workflow_dag_cycle_nodes"} {
		var raw string
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x)-ARRAY['execution_scope_id','execution_cycle','outcome_revision','funding_kind','repair_id','normal_task_id'] ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestWorkVersionMigrationPreservesNonemptyFilesTasksAndDAGs(t *testing.T) {
	f, _ := workVersionGraphFixture(t, workVersionPreviousSchema(t))
	workMetadataFileFixture(t, f)
	before := workLegacySnapshot(t, f)
	if err := database.Migrate(context.Background(), f.db, workMigrationSchemaThrough(t, "0062_media_work_version_identities.sql")); err != nil {
		t.Fatal(err)
	}
	var present bool
	if err := f.db.QueryRow(`SELECT to_regclass(current_schema()||'.works') IS NOT NULL AND to_regclass(current_schema()||'.work_versions') IS NOT NULL AND to_regclass(current_schema()||'.work_version_outputs') IS NOT NULL`).Scan(&present); err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("work version identity schema is absent")
	}
	if !reflect.DeepEqual(before, workLegacySnapshot(t, f)) {
		t.Fatal("upgrade changed existing file, task or execution facts")
	}
	var count int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM works)+(SELECT count(*) FROM work_versions)+(SELECT count(*) FROM work_version_outputs)`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("upgrade invented work versions or output provenance")
	}
}
