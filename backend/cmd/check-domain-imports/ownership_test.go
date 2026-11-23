package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the real executable: a new directory or an adapter spelling must not
// remove source from the boundary checks, and owner writes must remain usable.
func TestModuleOwnershipRegistry(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "check-domain-imports")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build real checker: %v\n%s", err, output)
	}
	tests := []struct {
		name, file, source, migration, rejected string
	}{
		{"unknown business module", "newdomain/rules.go", `package newdomain`, "", "unregistered module newdomain"},
		{"unknown adapter module", "newdomain/store/leak.go", `package store; import (_ "database/sql"; _ "dianying.local/backend/internal/billing/store")`, "", "unregistered module newdomain"},
		{"unknown test module", "newdomain/rules_test.go", `package newdomain`, "", "unregistered module newdomain"},
		{"known composition module", "identityruntime/runtime.go", `package identityruntime; import "database/sql"`, "", ""},
		{"known infrastructure module", "telemetry/metrics.go", `package telemetry`, "", ""},
		{"AI wallet write", "ai/store/leak.go", "package store\nconst q = `UPDATE billing_wallets SET available=0`", "", "billing_wallets"},
		{"AI wallet quoted CTE", "ai/store/leak.go", "package store\nconst q = `WITH changed AS (UPDATE ONLY (\"public\".\"billing_wallets\") SET available=0 RETURNING id) SELECT id FROM changed`", "", "billing_wallets"},
		{"AI wallet COPY FROM", "ai/store/leak.go", "package store\nconst q = `COPY public.\"billing_wallets\"(id,available) FROM STDIN`", "", "billing_wallets"},
		{"workflow identity write", "workflow/store/leak.go", "package store\nconst q = `INSERT INTO admin_users(id) VALUES($1)`", "", "admin_users"},
		{"billing creation delete", "billing/store/leak.go", "package store\nconst q = `DELETE FROM public.creation_video_tasks WHERE id=$1`", "", "creation_video_tasks"},
		{"catalog workflow merge", "catalog/store/leak.go", "package store\nconst q = `MERGE INTO workflow_jobs USING source ON false WHEN NOT MATCHED THEN INSERT(id) VALUES(source.id)`", "", "workflow_jobs"},
		{"infrastructure cannot write wallet", "telemetry/metrics.go", "package telemetry\nconst q = `UPDATE billing_wallets SET available=0`", "", "billing_wallets"},
		{"composition cannot write wallet", "identityruntime/runtime.go", "package identityruntime\nconst q = `DELETE FROM billing_wallets`", "", "billing_wallets"},
		{"readmodel is read only", "billing/readmodel/leak.go", "package readmodel\nconst q = `UPDATE billing_wallets SET available=0`", "", "billing_wallets"},
		{"readmodel cannot COPY FROM", "billing/readmodel/leak.go", "package readmodel\nconst q = `COPY billing_wallets FROM STDIN`", "", "billing_wallets"},
		{"owner writes wallet", "billing/store/allowed.go", "package store\nconst q = `UPDATE billing_wallets SET available=$1 WHERE id=$2`", "", ""},
		{"assets register exact work materials", "assets/store/merchant/allowed.go", "package merchant\nconst q = `INSERT INTO asset_work_materials(id) VALUES($1)`", "CREATE TABLE asset_work_materials(id uuid);", ""},
		{"media cannot write asset work materials", "media/store/leak.go", "package store\nconst q = `DELETE FROM asset_work_materials`", "", "asset_work_materials"},
		{"workflow owns job timing facts", "workflow/store/timing.go", "package store\nconst q = `INSERT INTO workflow_job_timing_events(job_id) VALUES($1)`", "CREATE TABLE workflow_job_timing_events(job_id uuid);", ""},
		{"monitoring cannot write workflow timing facts", "monitoring/store/leak.go", "package store\nconst q = `DELETE FROM workflow_job_timing_events`", "", "workflow_job_timing_events"},
		{"monitoring owns frozen reports", "monitoring/store/allowed.go", "package store\nconst q = `INSERT INTO monitoring_task_reports(id) VALUES($1)`", "CREATE TABLE monitoring_task_reports(id uuid);", ""},
		{"monitoring owns report exports", "monitoring/store/allowed.go", "package store\nconst q = `INSERT INTO monitoring_task_report_exports(id) VALUES($1)`", "CREATE TABLE monitoring_task_report_exports(id uuid);", ""},
		{"operations cannot write report exports", "ops/store/leak.go", "package store\nconst q = `DELETE FROM monitoring_task_report_exports`", "", "monitoring_task_report_exports"},
		{"creation cannot write monitoring reports", "creation/store/leak.go", "package store\nconst q = `UPDATE monitoring_task_reports SET document=$1`", "", "monitoring_task_reports"},
		{"monitoring readmodel cannot mutate frozen reports", "monitoring/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM monitoring_task_reports WHERE id=$1`", "", "monitoring_task_reports"},
		{"billing owns incremental settlement postings", "billing/store/allowed.go", "package store\nconst q = `INSERT INTO billing_settlement_grant_postings(ledger_id) VALUES($1)`", "CREATE TABLE billing_settlement_grant_postings(ledger_id uuid);", ""},
		{"application cannot write incremental settlement postings", "application/assembly.go", "package application\nconst q = `INSERT INTO billing_settlement_grant_postings(ledger_id) VALUES($1)`", "", "billing_settlement_grant_postings"},
		{"ops owns task input actions", "ops/store/allowed.go", "package store\nconst q = `INSERT INTO ops_task_input_actions(id) VALUES($1)`", "CREATE TABLE ops_task_input_actions(id uuid);", ""},
		{"creation cannot read ops task input actions", "creation/store/leak.go", "package store\nconst q = `SELECT id FROM ops_task_input_actions`", "", "ops_task_input_actions"},
		{"application cannot mutate ops task input actions", "application/leak.go", "package application\nconst q = `DELETE FROM ops_task_input_actions`", "", "ops_task_input_actions"},

		{"ops owns work quality appeals", "ops/store/allowed.go", "package store\nconst q = `INSERT INTO ops_work_quality_appeals(id) VALUES($1)`", "CREATE TABLE ops_work_quality_appeals(id uuid);", ""},
		{"media cannot write work quality appeals", "media/store/leak.go", "package store\nconst q = `UPDATE ops_work_quality_appeals SET id=$1`", "", "ops_work_quality_appeals"},
		{"media owns work inspections", "media/store/allowed.go", "package store\nconst q = `INSERT INTO work_version_inspections(id) VALUES($1)`", "CREATE TABLE work_version_inspections(id uuid);", ""},
		{"ops cannot alter work inspections", "ops/store/leak.go", "package store\nconst q = `UPDATE work_version_inspections SET id=$1`", "", "work_version_inspections"},
		{"media owns inspection associations", "media/store/allowed.go", "package store\nconst q = `INSERT INTO work_version_inspection_assessments(assessment_id) VALUES($1)`", "CREATE TABLE work_version_inspection_assessments(assessment_id uuid);", ""},
		{"ops cannot alter inspection associations", "ops/store/leak.go", "package store\nconst q = `UPDATE work_version_inspection_assessments SET assessment_id=$1`", "", "work_version_inspection_assessments"},
		{"owner imports wallet", "billing/store/allowed.go", "package store\nconst q = `COPY billing_wallets(id,available) FROM STDIN`", "", ""},
		{"owner exports wallet", "billing/readmodel/allowed.go", "package readmodel\nconst q = `COPY billing_wallets(id,available) TO STDOUT`", "", ""},
		{"owner exports query", "billing/readmodel/allowed.go", "package readmodel\nconst q = `COPY (SELECT id FROM billing_wallets) TO STDOUT`", "", ""},
		{"COPY query retains source restrictions", "ai/store/leak.go", "package store\nconst q = `COPY (SELECT id FROM workflow_runs) TO STDOUT`", "", "workflow_runs"},
		{"delete USING relations are reads", "billing/store/allowed.go", "package store\nconst q = `DELETE FROM billing_wallets USING billing_ledger, merchant_users WHERE billing_wallets.id=billing_ledger.id`", "", ""},
		{"delete parenthesized USING relations are reads", "billing/store/allowed.go", "package store\nconst q = `DELETE FROM billing_wallets USING (billing_ledger JOIN merchant_users ON true), admin_users WHERE true`", "", ""},
		{"delete USING does not hide target", "ai/store/leak.go", "package store\nconst q = `DELETE FROM billing_wallets USING ai_attempts, merchant_users WHERE billing_wallets.id=ai_attempts.id`", "", "billing_wallets"},
		{"owner writes project receipt", "creation/store/allowed.go", "package store\nconst q = `INSERT INTO asset_project_create_receipts(workspace_id) VALUES($1)`", "", ""},
		{"owner writes platform bytes", "filevault/store/allowed.go", "package store\nconst q = `INSERT INTO system_asset_files(id) VALUES($1)`", "", ""},
		{"current package price owner", "catalog/store/allowed.go", "package store\nconst q = `INSERT INTO platform_package_price_versions(id) VALUES($1)`", "", ""},
		{"future package price owner not yet migrated", "payment/store/leak.go", "package store\nconst q = `INSERT INTO platform_package_price_versions(id) VALUES($1)`", "", "platform_package_price_versions"},
		{"payment owns order snapshots", "payment/store/allowed.go", "package store\nconst q = `INSERT INTO payment_orders(id) VALUES($1)`", "CREATE TABLE payment_orders(id uuid);", ""},
		{"payment owns provider attempts", "payment/store/allowed.go", "package store\nconst q = `INSERT INTO payment_attempts(id) VALUES($1)`", "CREATE TABLE payment_attempts(id uuid);", ""},
		{"ops adapter reads billing notification source function", "ops/store/allowed.go", "package store\nconst q = `SELECT * FROM billing_lock_notification_source($1,$2)`", "", ""},
		{"historical wallet cannot receive writes", "billing/store/leak.go", "package store\nconst q = `INSERT INTO credits_wallets(id) VALUES($1)`", "", "credits_wallets"},
		{"historical quote cannot receive writes", "billing/store/leak.go", "package store\nconst q = `DELETE FROM billing_quotes`", "", "billing_quotes"},
		{"consolidated cost companion cannot receive writes", "billing/store/leak.go", "package store\nconst q = `INSERT INTO billing_cost_adjustments(receipt_id) VALUES($1)`", "", "billing_cost_adjustments"},
		{"cost revisions retain owner writes", "billing/store/allowed.go", "package store\nconst q = `INSERT INTO billing_cost_revisions(id) VALUES($1)`", "", ""},
		{"historical reads preserved", "billing/readmodel/allowed.go", "package readmodel\nconst q = `SELECT id FROM credits_wallets`", "", ""},
		{"read view owner cannot write", "filevault/store/leak.go", "package store\nconst q = `UPDATE filevault_versions SET status='ready'`", "", "filevault_versions"},
		{"read view consumer cannot write", "assets/store/leak.go", "package store\nconst q = `DELETE FROM filevault_versions`", "", "filevault_versions"},
		{"registered writable view", "workspace/store/allowed.go", "package store\nconst q = `INSERT INTO workspace_invitations(id) VALUES($1)`", "", ""},
		{"writable view wrong owner", "identity/store/leak.go", "package store\nconst q = `UPDATE workspace_invitations SET id=$1`", "", "workspace_invitations"},
		{"all truncate relations protected", "billing/store/leak.go", "package store\nconst q = `TRUNCATE TABLE billing_wallets, public.workflow_jobs CASCADE`", "", "workflow_jobs"},
		{"same file constant write", "ai/store/leak.go", "package store\nconst table = \"billing_\" + \"wallets\"\nconst q = \"UPDATE \" + table + \" SET available=0\"", "", "billing_wallets"},
		{"migration registered table", "billing/store/allowed.go", `package store`, `CREATE TABLE IF NOT EXISTS public."billing_wallets"(id uuid);`, ""},
		{"migration new unregistered table", "billing/store/allowed.go", `package store`, `CREATE TABLE billing_future_balance(id uuid);`, "unregistered migration relation billing_future_balance"},
		{"migration global temporary table", "billing/store/allowed.go", `package store`, `CREATE GLOBAL TEMPORARY TABLE billing_future_balance(id uuid);`, "unregistered migration relation billing_future_balance"},
		{"migration local temporary table", "billing/store/allowed.go", `package store`, `CREATE LOCAL TEMP TABLE billing_future_balance(id uuid);`, "unregistered migration relation billing_future_balance"},
		{"migration quoted case is distinct", "billing/store/allowed.go", `package store`, `CREATE TABLE "BILLING_WALLETS"(id uuid);`, "unregistered migration relation BILLING_WALLETS"},
		{"migration quoted schema case is distinct", "billing/store/allowed.go", `package store`, `CREATE TABLE "PUBLIC"."billing_wallets"(id uuid);`, "unregistered migration relation PUBLIC.billing_wallets"},
		{"migration quoted digit relation", "billing/store/allowed.go", `package store`, `CREATE TABLE "2_new_relation"(id uuid);`, "unregistered migration relation 2_new_relation"},
		{"migration quoted unicode relation", "billing/store/allowed.go", `package store`, `CREATE TABLE "新关系"(id uuid);`, "unregistered migration relation 新关系"},
		{"migration unparsed relation is rejected", "billing/store/allowed.go", `package store`, `CREATE TABLE (id uuid);`, "unrecognized migration relation"},
		{"migration new unregistered view", "billing/store/allowed.go", `package store`, `CREATE VIEW billing_future_balance AS SELECT 1 AS id;`, "unregistered migration relation billing_future_balance"},
		{"migration unknown nonpublic relation", "billing/store/allowed.go", `package store`, `CREATE TABLE other.billing_wallets(id uuid);`, "unregistered migration relation other.billing_wallets"},
		{"migration renamed table needs registration", "billing/store/allowed.go", `package store`, `CREATE TABLE billing_wallets(id uuid); ALTER TABLE billing_wallets RENAME TO billing_future_balance;`, "unregistered migration relation billing_future_balance"},
		{"migration rename retains schema", "billing/store/allowed.go", `package store`, `CREATE TABLE other.old_wallet(id uuid); ALTER TABLE other.old_wallet RENAME TO billing_wallets;`, "unregistered migration relation other.billing_wallets"},
		{"migration absent conditional rename is inert", "billing/store/allowed.go", `package store`, `ALTER TABLE IF EXISTS old_prototype RENAME TO new_prototype;`, ""},
		{"migration dropped conditional rename is inert", "billing/store/allowed.go", `package store`, `CREATE TABLE old_prototype(id uuid); DROP TABLE old_prototype; ALTER TABLE IF EXISTS old_prototype RENAME TO new_prototype;`, ""},
		{"migration schema move needs registration", "billing/store/allowed.go", `package store`, `CREATE TABLE billing_wallets(id uuid); ALTER TABLE billing_wallets SET SCHEMA other;`, "unregistered migration relation other.billing_wallets"},
		{"migration historical dropped table", "catalog/store/allowed.go", `package store`, `CREATE TABLE old_prototype(id uuid); DROP TABLE old_prototype;`, ""},
		{"migration drop then recreate is live", "assets/store/allowed.go", `package store`, `CREATE TABLE system_assets(id uuid); DROP TABLE system_assets; CREATE TABLE system_assets(id uuid);`, ""},
		{"migration comments and strings are not DDL", "catalog/store/allowed.go", `package store`, "-- CREATE TABLE invented(id uuid);\nSELECT 'CREATE TABLE invented(id uuid)'; /* CREATE VIEW invented AS SELECT 1 */", ""},
		{"migration function text is not top level DDL", "catalog/store/allowed.go", `package store`, `CREATE FUNCTION sample() RETURNS text LANGUAGE sql AS $body$ SELECT 'CREATE TABLE invented(id uuid)' $body$;`, ""},
		{"migration dollar in line comment cannot hide DDL", "catalog/store/allowed.go", `package store`, "-- $$ is only a comment\nCREATE TABLE billing_future_balance(id uuid); SELECT $$text$$;", "unregistered migration relation billing_future_balance"},
		{"migration dollar in block comment cannot hide DDL", "catalog/store/allowed.go", `package store`, "/* $$ is only a comment */ CREATE TABLE billing_future_balance(id uuid); SELECT $$text$$;", "unregistered migration relation billing_future_balance"},
		{"migration dollar in literal cannot hide DDL", "catalog/store/allowed.go", `package store`, "SELECT '$$'; CREATE TABLE billing_future_balance(id uuid); SELECT $$text$$;", "unregistered migration relation billing_future_balance"},
		{"migration escape string cannot hide DDL", "catalog/store/allowed.go", `package store`, `SELECT E'\''; CREATE TABLE unregistered_escape(id uuid);`, "unregistered migration relation unregistered_escape"},
		{"migration lowercase escape string cannot hide DDL", "catalog/store/allowed.go", `package store`, `SELECT e'\''; CREATE TABLE unregistered_escape(id uuid);`, "unregistered migration relation unregistered_escape"},
		{"migration registered view", "workflow/store/allowed.go", `package store`, `CREATE OR REPLACE VIEW workflow_ai_control_run_sources AS SELECT 1 AS id;`, ""},
		{"migration relation kind mismatch", "workflow/store/allowed.go", `package store`, `CREATE TABLE workflow_ai_control_run_sources(id uuid);`, "migration relation kind"},
		{"migration conditional create preserves original kind", "workflow/store/allowed.go", `package store`, `CREATE TABLE workflow_ai_control_run_sources(id uuid); CREATE MATERIALIZED VIEW IF NOT EXISTS workflow_ai_control_run_sources AS SELECT 1 AS id;`, "migration relation kind"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, filepath.Join(root, "backend", "internal", tt.file), tt.source)
			if tt.migration != "" {
				writeFixture(t, filepath.Join(root, "backend", "migrations", "0001_fixture.sql"), tt.migration)
			}
			output, err := exec.Command(binary, root).CombinedOutput()
			if tt.rejected == "" {
				if err != nil {
					t.Fatalf("approved owner boundary rejected: %v\n%s", err, output)
				}
				return
			}
			if err == nil {
				t.Fatalf("checker accepted forbidden boundary %s", tt.rejected)
			}
			if !strings.Contains(string(output), tt.rejected) {
				t.Fatalf("checker failed for an unrelated reason: %v\n%s", err, output)
			}
		})
	}
}

func writeFixture(t *testing.T, path, source string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}
