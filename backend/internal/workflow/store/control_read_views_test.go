package workflowstore

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

// The AI consumer needs execution provenance, never mutable job/run records or
// payloads. A view becoming writable or exposing new columns breaks that port.
func TestWorkflowAIControlReadViewsRestrictColumnsAndRejectWrites(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	for _, entry := range []struct {
		view    string
		columns []string
	}{
		{"workflow_ai_control_run_sources", []string{"workspace_id", "id", "project_id", "video_task_id", "request_id", "workflow_type", "funding_kind", "repair_id"}},
		// AI uses the kind to distinguish regeneration closures from original paid lines.
		{"workflow_ai_control_job_sources", []string{"workspace_id", "id", "run_id", "kind"}},
	} {
		t.Run(entry.view, func(t *testing.T) {
			rows, err := db.Query("SELECT * FROM " + entry.view + " LIMIT 0")
			if err != nil {
				t.Fatalf("workflow control source unavailable: %v", err)
			}
			columns, err := rows.Columns()
			rows.Close()
			if err != nil || !reflect.DeepEqual(columns, entry.columns) {
				t.Fatalf("source projection exposed unexpected fields: %v, %v", columns, err)
			}
			for _, statement := range []string{
				"INSERT INTO " + entry.view + "(id) VALUES('00000000-0000-4000-8000-000000000001')",
				"UPDATE " + entry.view + " SET id=id",
				"DELETE FROM " + entry.view,
			} {
				_, err := db.Exec(statement)
				var postgres *pgconn.PgError
				if !errors.As(err, &postgres) || postgres.Code != "55000" {
					t.Fatalf("source view must reject writes as non-updatable: %s: %v", statement, err)
				}
			}
		})
	}
}

// A control origin is a point lookup inside a bounded maintenance loop. The
// source views must not turn each lookup into a scan of every run in a space.
func TestWorkflowAIControlReadViewsKeepOriginLookupBounded(t *testing.T) {
	db := testutil.Database(t)
	for _, statement := range []string{
		`CREATE TABLE workflow_runs(id uuid PRIMARY KEY,workspace_id uuid NOT NULL,project_id uuid NOT NULL,video_task_id uuid NOT NULL,request_id uuid NOT NULL,workflow_type text NOT NULL,funding_kind text NOT NULL,repair_id uuid,UNIQUE(workspace_id,id))`,
		`CREATE TABLE workflow_jobs(id uuid PRIMARY KEY,workspace_id uuid NOT NULL,run_id uuid NOT NULL,UNIQUE(workspace_id,run_id,id))`,
		`CREATE TABLE ai_attempts(id uuid PRIMARY KEY,workspace_id uuid NOT NULL,job_id uuid NOT NULL,run_id uuid NOT NULL,attempt_number bigint NOT NULL,UNIQUE(workspace_id,id))`,
		`CREATE TABLE ai_execution_control_entries(workspace_id uuid NOT NULL,attempt_id uuid NOT NULL,budget_reference text NOT NULL,item_key text NOT NULL,PRIMARY KEY(workspace_id,attempt_id))`,
		`INSERT INTO workflow_runs SELECT md5('run-'||n)::uuid,'11111111-1111-4111-8111-111111111111',md5('project-'||n)::uuid,md5('task-'||n)::uuid,md5('request-'||n)::uuid,'marketing_video','quote',NULL FROM generate_series(1,10000) n`,
		`INSERT INTO workflow_jobs SELECT md5('job-'||n)::uuid,'11111111-1111-4111-8111-111111111111',md5('run-'||n)::uuid FROM generate_series(1,10000) n`,
		`INSERT INTO ai_attempts SELECT md5('attempt-'||n)::uuid,'11111111-1111-4111-8111-111111111111',md5('job-'||n)::uuid,md5('run-'||n)::uuid,1 FROM generate_series(1,10000) n`,
		`INSERT INTO ai_execution_control_entries SELECT workspace_id,id,'synthetic-budget','script' FROM ai_attempts`,
		`ANALYZE workflow_runs`, `ANALYZE workflow_jobs`, `ANALYZE ai_attempts`, `ANALYZE ai_execution_control_entries`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	projection, err := migrations.Files.ReadFile("0108_workflow_ai_control_read_views.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(projection)); err != nil {
		t.Fatal(err)
	}
	var planJSON []byte
	err = db.QueryRow(`EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON)
 SELECT a.job_id::text,a.attempt_number,r.project_id::text,r.video_task_id::text,r.request_id::text,t.budget_reference,t.item_key
 FROM ai_attempts a
 JOIN ai_execution_control_entries t ON t.workspace_id=a.workspace_id AND t.attempt_id=a.id
 JOIN workflow_ai_control_job_sources j ON j.workspace_id=a.workspace_id AND j.id=a.job_id AND j.run_id=a.run_id
 JOIN workflow_ai_control_run_sources r ON r.workspace_id=j.workspace_id AND r.id=j.run_id
 WHERE a.workspace_id=$1 AND a.id=md5($2)::uuid AND r.workflow_type='marketing_video'`, "11111111-1111-4111-8111-111111111111", "attempt-5000").Scan(&planJSON)
	if err != nil {
		t.Fatal(err)
	}
	var plans []struct {
		Plan explainSourceNode `json:"Plan"`
	}
	if err = json.Unmarshal(planJSON, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("invalid explain result: %s: %v", planJSON, err)
	}
	if plans[0].Plan.Rows != 1 {
		t.Fatalf("origin point lookup returned %v rows", plans[0].Plan.Rows)
	}
	inspected := map[string]float64{}
	var inspect func(explainSourceNode)
	inspect = func(node explainSourceNode) {
		if node.Relation == "workflow_runs" || node.Relation == "workflow_jobs" {
			inspected[node.Relation] += (node.Rows + node.Filtered + node.Rechecked) * node.Loops
		}
		for _, child := range node.Plans {
			inspect(child)
		}
	}
	inspect(plans[0].Plan)
	for _, relation := range []string{"workflow_runs", "workflow_jobs"} {
		n, found := inspected[relation]
		if !found || n < 1 || n > 100 {
			t.Errorf("origin point lookup inspected %v rows of %s (10000 available), want 1..100", n, relation)
		}
	}
	t.Logf("source rows inspected: %v", inspected)
}

type explainSourceNode struct {
	Relation  string              `json:"Relation Name"`
	Rows      float64             `json:"Actual Rows"`
	Loops     float64             `json:"Actual Loops"`
	Filtered  float64             `json:"Rows Removed by Filter"`
	Rechecked float64             `json:"Rows Removed by Index Recheck"`
	Plans     []explainSourceNode `json:"Plans"`
}
