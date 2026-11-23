package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These fixtures exercise the same standalone executable used by the shell
// entry point. Removing source-table enforcement must make the rejection cases
// fail, even when the consumer hides SQL in its persistence adapter.
func TestSourceTableBoundaries(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "check-domain-imports")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build real checker: %v\n%s", err, output)
	}
	tests := []struct {
		name, file, source, rejected string
	}{
		{"asset audit insert", "assets/store/leak.go", "package store\nconst q = `INSERT INTO identity_audit(id) VALUES($1)`", "identity_audit"},
		{"asset audit update schema", "assets/store/leak.go", "package store\nconst q = `UPDATE public.identity_audit SET action=$1`", "identity_audit"},
		{"asset audit delete quoted", "assets/store/leak.go", "package store\nconst q = `DELETE FROM \"public\".\"identity_audit\" WHERE id=$1`", "identity_audit"},
		{"asset audit constant concatenation", "assets/store/leak.go", "package store\nconst table = \"identity_\" + \"audit\"\nconst q = \"INSERT INTO \" + table + \"(id) VALUES($1)\"", "identity_audit"},
		{"asset audit comments", "assets/readmodel/leak.go", "package readmodel\nconst q = `INSERT /* original transaction */ INTO public./* owner */\"identity_audit\"(id) VALUES($1)`", "identity_audit"},
		{"asset audit CTE insert", "assets/store/leak.go", "package store\nconst q = `WITH written AS (INSERT INTO identity_audit(id) VALUES($1) RETURNING id) SELECT id FROM written`", "identity_audit"},
		{"asset audit CTE update", "assets/store/leak.go", "package store\nconst q = `WITH written AS (UPDATE ONLY public.identity_audit SET action=$1 RETURNING id) SELECT id FROM written`", "identity_audit"},
		{"asset audit CTE delete", "assets/store/leak.go", "package store\nconst q = `WITH written AS (DELETE FROM ONLY identity_audit RETURNING id) SELECT id FROM written`", "identity_audit"},
		{"asset audit ONLY parenthesized", "assets/store/leak.go", "package store\nconst q = `UPDATE ONLY (public.identity_audit) SET action=$1`", "identity_audit"},
		{"asset audit truncate", "assets/store/leak.go", "package store\nconst q = `TRUNCATE TABLE identity_audit`", "identity_audit"},
		{"asset audit multi table truncate", "assets/store/leak.go", "package store\nconst q = `TRUNCATE TABLE asset_profiles, public.\"identity_audit\" CASCADE`", "identity_audit"},
		{"catalog permission read", "catalog/store/leak.go", "package store\nconst q = `SELECT permissions FROM admin_users WHERE id=$1`", "admin_users"},
		{"catalog publication join", "catalog/store/leak.go", "package store\nconst q = `SELECT p.id FROM platform_catalog_publications p\nLEFT JOIN \"public\".\"admin_users\" a ON a.id=p.published_by`", "admin_users"},
		{"catalog asset use", "catalog/readmodel/leak.go", "package readmodel\nconst q = `SELECT EXISTS(SELECT 1 FROM system_assets WHERE status='active')`", "system_assets"},
		{"catalog asset split tokens", "catalog/store/leak.go", "package store\nconst table = \"system_assets\"\nconst q = \"SELECT id FR\" + \"OM public.\" + table", "system_assets"},
		{"catalog comma join", "catalog/store/leak.go", "package store\nconst q = `SELECT a.id FROM platform_templates t, system_assets a WHERE a.id=t.id`", "system_assets"},
		{"ai workflow run read", "ai/store/leak.go", "package store\nconst q = `SELECT funding_kind FROM workflow_runs WHERE id=$1`", "workflow_runs"},
		{"ai workflow job join", "ai/store/leak.go", "package store\nconst q = `SELECT a.id FROM ai_attempts a\nJOIN public.\"workflow_jobs\" j ON j.id=a.job_id`", "workflow_jobs"},
		{"ai workflow FROM ONLY", "ai/store/leak.go", "package store\nconst q = `SELECT id FROM ONLY public.workflow_runs`", "workflow_runs"},
		{"ai workflow ONLY parenthesized", "ai/store/leak.go", "package store\nconst q = `SELECT id FROM ONLY (public.workflow_runs)`", "workflow_runs"},
		{"ai workflow constant concatenation", "ai/readmodel/leak.go", "package readmodel\nconst table = \"workflow_\" + \"runs\"\nconst q = \"SELECT id FROM \" + table", "workflow_runs"},
		{"ai parenthesized workflow join", "ai/store/leak.go", "package store\nconst q = `SELECT r.id FROM (public.workflow_runs AS r JOIN ai_attempts AS a ON a.run_id=r.id)`", "workflow_runs"},
		{"catalog parenthesized view consumer", "catalog/store/leak.go", "package store\nconst q = `SELECT r.id FROM (public.workflow_ai_control_run_sources AS r JOIN platform_templates AS t ON t.id=r.id)`", "workflow_ai_control_run_sources"},
		{"catalog parenthesized asset join", "catalog/store/leak.go", "package store\nconst q = `SELECT a.id FROM (public.system_assets AS a JOIN platform_templates AS t ON t.id=a.id)`", "system_assets"},
		{"ai TABLE shorthand", "ai/store/leak.go", "package store\nconst q = `TABLE public.workflow_runs`", "workflow_runs"},
		{"catalog TABLE shorthand", "catalog/store/leak.go", "package store\nconst q = `TABLE public.admin_users`", "admin_users"},
		{"ai inherited string constant", "ai/store/leak.go", "package store\nconst (base = \"workflow_runs\"; table)\nconst q = \"SELECT id FROM \" + table", "workflow_runs"},
		{"ai unregistered workflow view", "ai/store/leak.go", "package store\nconst q = `SELECT id FROM workflow_ai_other_sources`", "workflow_ai_other_sources"},
		{"ai run view write", "ai/store/leak.go", "package store\nconst q = `UPDATE workflow_ai_control_run_sources SET funding_kind='quote'`", "workflow_ai_control_run_sources"},
		{"ai job view delete", "ai/store/leak.go", "package store\nconst q = `DELETE FROM \"public\".\"workflow_ai_control_job_sources\" WHERE id=$1`", "workflow_ai_control_job_sources"},
		{"owner cannot write read view", "workflow/store/leak.go", "package store\nconst q = `INSERT INTO workflow_ai_control_run_sources(id) VALUES($1)`", "workflow_ai_control_run_sources"},
		{"creation cannot write workflow task sources", "creation/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM workflow_task_job_sources`", "workflow_task_job_sources"},
		{"unregistered workflow task source consumer", "catalog/store/leak.go", "package store\nconst q = `SELECT job_id FROM workflow_task_job_sources`", "workflow_task_job_sources"},
		{"creation reads workflow task sources", "creation/readmodel/allowed.go", "package readmodel\nconst q = `SELECT root_job_id,cycle FROM workflow_task_job_sources`", ""},
		{"creation cannot write workflow task result times", "creation/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM workflow_task_result_times`", "workflow_task_result_times"},
		{"unregistered workflow task result time consumer", "catalog/store/leak.go", "package store\nconst q = `SELECT occurred_at FROM workflow_task_result_times`", "workflow_task_result_times"},
		{"creation reads workflow task result times", "creation/readmodel/allowed.go", "package readmodel\nconst q = `SELECT occurred_at,recorded_at FROM workflow_task_result_times`", ""},
		{"creation cannot write workflow storyboard releases for monitoring", "creation/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM workflow_task_storyboard_sources`", "workflow_task_storyboard_sources"},
		{"catalog cannot read workflow storyboard releases for monitoring", "catalog/store/leak.go", "package store\nconst q = `SELECT storyboard FROM workflow_task_storyboard_sources`", "workflow_task_storyboard_sources"},
		{"creation reads workflow storyboard releases for monitoring", "creation/readmodel/allowed.go", "package readmodel\nconst q = `SELECT id,storyboard FROM workflow_task_storyboard_sources`", ""},
		{"creation cannot write media task assessment sources", "creation/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM media_task_assessment_sources`", "media_task_assessment_sources"},
		{"catalog cannot read media task assessment sources", "catalog/store/leak.go", "package store\nconst q = `SELECT state FROM media_task_assessment_sources`", "media_task_assessment_sources"},
		{"creation reads media task assessment sources", "creation/readmodel/allowed.go", "package readmodel\nconst q = `SELECT work_version_id,state FROM media_task_assessment_sources`", ""},
		{"creation cannot write ops attribution sources", "creation/readmodel/leak.go", "package readmodel\nconst q = `DELETE FROM ops_task_attribution_sources`", "ops_task_attribution_sources"},
		{"catalog cannot read ops attribution sources", "catalog/store/leak.go", "package store\nconst q = `SELECT cause FROM ops_task_attribution_sources`", "ops_task_attribution_sources"},
		{"creation reads ops attribution sources", "creation/readmodel/allowed.go", "package readmodel\nconst q = `SELECT cause FROM ops_task_attribution_sources`", ""},
		{"ops cannot write creation failure sources", "ops/store/leak.go", "package store\nconst q = `DELETE FROM creation_ticket_failure_sources`", "creation_ticket_failure_sources"},
		{"ops reads creation failure sources", "ops/store/allowed.go", "package store\nconst q = `SELECT revision FROM creation_ticket_failure_sources`", ""},
		{"unregistered view consumer", "catalog/store/leak.go", "package store\nconst q = `SELECT id FROM workflow_ai_control_run_sources`", "workflow_ai_control_run_sources"},
		{"identity owns audit", "identity/store/allowed.go", "package store\nconst q = `INSERT INTO identity_audit(id) VALUES($1)`", ""},
		{"identity owns admin accounts", "identity/store/allowed.go", "package store\nconst q = `SELECT permissions FROM admin_users`", ""},
		{"assets owns system assets", "assets/store/allowed.go", "package store\nconst q = `SELECT id FROM system_assets`", ""},
		{"workflow owns runs", "workflow/store/allowed.go", "package store\nconst q = `SELECT funding_kind FROM workflow_runs`", ""},
		{"ai reads run view", "ai/store/allowed.go", "package store\nconst q = `SELECT funding_kind FROM public.\"workflow_ai_control_run_sources\"`", ""},
		{"ai reads job view", "ai/readmodel/allowed.go", "package readmodel\nconst q = `SELECT run_id FROM workflow_ai_control_job_sources`", ""},
		{"ai parenthesized source view", "ai/store/allowed.go", "package store\nconst q = `SELECT r.id FROM (public.workflow_ai_control_run_sources AS r JOIN ai_attempts AS a ON a.run_id=r.id)`", ""},
		{"ai TABLE source view", "ai/store/allowed.go", "package store\nconst q = `TABLE public.workflow_ai_control_run_sources`", ""},
		{"workflow TABLE owner", "workflow/store/allowed.go", "package store\nconst q = `TABLE public.workflow_runs`", ""},
		{"workflow reads owned view", "workflow/store/allowed.go", "package store\nconst q = `SELECT id FROM workflow_ai_control_job_sources`", ""},
		{"sql literal is not a relation", "ai/store/allowed.go", "package store\nconst q = `SELECT 'FROM workflow_runs' AS message FROM ai_attempts`", ""},
		{"sql comment is not a relation", "ai/store/allowed.go", "package store\nconst q = `SELECT id FROM ai_attempts /* JOIN workflow_jobs */ -- FROM workflow_runs\nWHERE id=$1`", ""},
		{"quoted keyword alias is not a source", "ai/store/allowed.go", "package store\nconst q = `SELECT \"from\" workflow_runs FROM ai_attempts`", ""},
		{"asset audit owner capability", "assets/store/allowed.go", "package store\nimport \"dianying.local/backend/internal/identity/infra\"", ""},
		{"catalog identity owner capability", "catalog/store/allowed.go", "package store\nimport \"dianying.local/backend/internal/identity/store\"", ""},
		{"catalog asset read adapter", "catalog/store/allowed.go", "package store\nimport \"dianying.local/backend/internal/assets/readmodel\"", ""},
		{"catalog asset business dependency", "catalog/leak.go", "package catalog\nimport \"dianying.local/backend/internal/assets/readmodel\"", "forbidden"},
		{"catalog asset write adapter", "catalog/store/leak.go", "package store\nimport \"dianying.local/backend/internal/assets/store\"", "forbidden"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "backend", "internal", tt.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.source), 0o644); err != nil {
				t.Fatal(err)
			}
			output, err := exec.Command(binary, root).CombinedOutput()
			if tt.rejected == "" {
				if err != nil {
					t.Fatalf("approved owner capability rejected: %v\n%s", err, output)
				}
				return
			}
			if err == nil {
				t.Fatalf("checker accepted forbidden boundary %s", tt.rejected)
			}
			if !strings.Contains(string(output), tt.rejected) || !strings.Contains(string(output), "forbidden") {
				t.Fatalf("checker failed for an unrelated reason: %v\n%s", err, output)
			}
		})
	}
}
