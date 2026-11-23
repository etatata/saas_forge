package application

import (
	"context"
	"database/sql"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/migrations"
)

func workAxesPreviousSchema(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "0063_" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = &fstest.MapFile{Data: raw}
	}
	return out
}
func TestWorkAxesMigrationPreservesPublishedOutputWithoutInventingAssessments(t *testing.T) {
	f, g := workVersionGraphFixture(t, workAxesPreviousSchema(t))
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	if _, _, err := publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version}); err != nil {
		t.Fatal(err)
	}
	before := workStateSnapshot(t, f)
	if err := database.Migrate(ctx, f.db, workMigrationSchemaThrough(t, "0063_media_work_version_axes.sql")); err != nil {
		t.Fatal(err)
	}
	var present bool
	if err := f.db.QueryRow(`SELECT to_regclass(current_schema()||'.work_version_assessment_events') IS NOT NULL AND to_regclass(current_schema()||'.work_version_axis_heads') IS NOT NULL AND to_regclass(current_schema()||'.work_version_assessment_outbox') IS NOT NULL`).Scan(&present); err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("work version assessment schema is absent")
	}
	if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
		t.Fatal("axis migration changed existing output or execution facts")
	}
	var total int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM work_version_assessment_events)+(SELECT count(*) FROM work_version_axis_heads)+(SELECT count(*) FROM work_version_assessment_outbox)`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatal("published bytes were promoted to assessed/accepted without evidence")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		a, err := media.ReadVersionAxesTx(ctx, mediastore.New(tx), f.wid, v.ID)
		if err != nil {
			return err
		}
		if a.Technical.State != "pending" || a.Review.Machine.State != "unknown" || a.Quality.State != "unreviewed" || a.Acceptance.State != "unaccepted" {
			t.Fatal("upgrade inferred assessments from an existing output")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Compare the original fields across directory cleanup and later migrations.
// The latest-schema checks below assert the values of new fields separately.
func workOrganizationUpgradeSnapshot(t *testing.T, f admissionFixture, beforeCleanup bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{
		"files", "file_versions", "file_replicas", "upload_sessions", "asset_licenses", "asset_folders", "asset_organizations",
		"projects", "creation_requests", "creation_request_bodies", "creation_video_tasks", "creation_task_events",
		"creation_confirmations", "creation_stages", "creation_confirmation_actions", "creation_task_execution_scopes",
		"creation_task_outcome_events", "creation_task_outcome_outbox", "creation_task_outcome_inbox", "creation_task_final_outputs",
		"workflow_runs", "workflow_jobs", "workflow_job_results", "workflow_outbox", "workflow_dags", "workflow_dag_nodes",
		"workflow_dag_edges", "workflow_dag_cycles", "workflow_dag_cycle_nodes", "workflow_dag_checkpoints",
		"workflow_dag_dependency_closures", "workflow_dag_inbox", "workflow_dag_outbox", "workflow_dag_recoveries",
		"works", "work_versions", "work_version_outputs", "work_version_assessment_events", "work_version_axis_heads", "work_version_assessment_outbox",
	} {
		row := "to_jsonb(x)"
		if beforeCleanup && table == "file_versions" {
			row += "-ARRAY['folder_id','organization_revision']"
		}
		if table == "work_versions" {
			row += "-'production_range'"
		}
		if table == "workflow_dags" {
			row += "-'sample_continuation_id'"
		}
		if table == "creation_task_outcome_events" {
			row += "-ARRAY['wait_id','resume_expiry_event_id']"
		}
		var raw string
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(` + row + ` ORDER BY (` + row + `)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestFileOrganizationMigrationPreservesPublishedWorkAndFourAxes(t *testing.T) {
	f, g := workVersionGraphFixture(t, workMigrationSchemaThrough(t, "0112_billing_set_conservation.sql"))
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	folder, replica, license := identity.NewID(), identity.NewID(), identity.NewID()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO asset_folders(id,workspace_id,name,created_by) VALUES($1,$2,'preserved output directory',$3)`, []any{folder, f.wid, f.session.UserID}},
		{`INSERT INTO asset_organizations(workspace_id,version_id,folder_id,revision) VALUES($1,$2,$3,7)`, []any{f.wid, version, folder}},
		{`INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at) VALUES($1,$2,$3,'local-development',$4,$5,64,'ready',clock_timestamp())`, []any{replica, f.wid, version, "synthetic-output/" + replica, strings.Repeat("c", 64)}},
		{`INSERT INTO asset_licenses(id,workspace_id,subject_type,subject_id,purpose,region,starts_at,expires_at,evidence_ref,rights_basis,scope,created_by) VALUES($1,$2,'file',$3,'marketing','CN',clock_timestamp(),clock_timestamp()+interval '1 year','synthetic migration evidence','synthetic','workspace',$4)`, []any{license, f.wid, version, f.session.UserID}},
	} {
		if _, err := f.db.ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	job, resultID := claimCompose(t, f), identity.NewID()
	cfg := axesConfig()
	verify := cfg.VerifyTechnical
	cfg.VerifyTechnical = func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
		proof, err := verify(ctx, tx, target, in)
		proof.TechnicalResultID = resultID
		return proof, err
	}
	a := NewWorkAssessments(f.transactions, f.service, cfg)
	var output media.WorkOutput
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), job.Proof(), workflow.JobCompletion{ID: resultID, Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), result, strings.Repeat("c", 64)); err != nil {
				return err
			}
			var err error
			output, err = BindComposedOutputTx(ctx, tx, result, v.ID, media.FileReference{FileID: file, VersionID: version})
			if err != nil {
				return err
			}
			_, err = a.RecordTechnicalTx(ctx, tx, result, axesInput(v, output, media.TechnicalStream, "succeeded", "SPEC_CONFIRMED", 0))
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	admin := axesAdmin(t, f)
	if _, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, output, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, axesInput(v, output, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(v, output, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); err != nil {
		t.Fatal(err)
	}
	beforeAxes, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate := media.EvaluateVersionAxes(beforeAxes)
	if !gate.Technical || !gate.Review || !gate.Quality || !gate.Accepted {
		t.Fatal("migration fixture lacks independent facts for all four axes")
	}
	before := workOrganizationUpgradeSnapshot(t, f, true)
	for attempt := 0; attempt < 2; attempt++ {
		if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
			t.Fatal(err)
		}
		after := workOrganizationUpgradeSnapshot(t, f, false)
		for table, expected := range before {
			if actual := after[table]; actual != expected {
				t.Fatalf("directory cleanup or replay changed %s facts", table)
			}
		}
		afterAxes, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
		if err != nil || !reflect.DeepEqual(beforeAxes, afterAxes) {
			t.Fatal("directory cleanup or replay changed exact work output axes", err)
		}
		var legacyColumns, exactReference int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='file_versions' AND column_name IN ('folder_id','organization_revision')`).Scan(&legacyColumns); err != nil || legacyColumns != 0 {
			t.Fatal("latest migration did not remove the authorized legacy columns", err)
		}
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM work_version_outputs o JOIN file_versions f ON f.workspace_id=o.workspace_id AND f.file_id=o.file_id AND f.id=o.file_version_id AND f.state=o.file_state AND f.sha256=o.file_sha256 AND f.byte_size=o.byte_size JOIN asset_organizations a ON a.workspace_id=f.workspace_id AND a.version_id=f.id WHERE o.workspace_id=$1 AND o.work_version_id=$2 AND o.result_id=$3 AND o.graph_id=$4 AND a.folder_id=$5 AND a.revision=7`, f.wid, v.ID, resultID, g.ID, folder).Scan(&exactReference); err != nil || exactReference != 1 {
			t.Fatal("latest migration lost exact output/file/DAG/directory association", err)
		}
		var productionRange []byte
		if err := f.db.QueryRowContext(ctx, `SELECT production_range FROM work_versions WHERE id=$1`, v.ID).Scan(&productionRange); err != nil || productionRange != nil {
			t.Fatal("historical work was assigned a new production range", err)
		}
		var continuations int
		if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM workflow_dags WHERE sample_continuation_id IS NOT NULL)
 + (SELECT count(*) FROM workflow_sample_continuations) + (SELECT count(*) FROM workflow_sample_continuation_actions)`).Scan(&continuations); err != nil || continuations != 0 {
			t.Fatal("historical graphs acquired continuation authorization", continuations, err)
		}
		var waits int
		if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM creation_task_waits)
 + (SELECT count(*) FROM creation_task_outcome_events WHERE wait_id IS NOT NULL OR resume_expiry_event_id IS NOT NULL)`).Scan(&waits); err != nil || waits != 0 {
			t.Fatal("historical task outcomes acquired a new wait", waits, err)
		}
	}
}
