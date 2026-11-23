package application

import (
	"context"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	"dianying.local/backend/migrations"
)

func localFailureIntegrationHistory(t *testing.T, advancedWithoutFailure bool) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if advancedWithoutFailure {
			// Freeze the historical divergent branch before migrations that
			// require 0054. Its rejection must happen in Migrate, not setup.
			if e.Name() >= "0061_" {
				continue
			}
			if e.Name() == "0054_creation_local_job_failures.sql" {
				continue
			}
		} else if e.Name() >= "0055_" {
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

func TestLocalFailureIntegrationKeepsOriginalTaskWithoutProviderAttempt(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal("missing queued fixture job", found, err)
	}
	result, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, job.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"})
	if err != nil {
		t.Fatal(err)
	}
	var tasks, requests, attempts, external, events int
	var task, request, status string
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM creation_requests),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_attempt_external_ids),(SELECT count(*) FROM creation_task_events WHERE kind='local_execution_failed'),e.video_task_id::text,e.request_id::text,t.status FROM creation_task_events e JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id WHERE e.job_result_id=$1`, result.ID).Scan(&tasks, &requests, &attempts, &external, &events, &task, &request, &status); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || requests != 1 || events != 1 || attempts != 0 || external != 0 || task != job.VideoTaskID || request != job.RequestID {
		t.Fatal("local failure changed task denominator or invented provider evidence")
	}
	if status != "queued" {
		t.Fatal("recording a local fact unexpectedly performed task aggregation", status)
	}
}

func TestLocalFailureIntegrationPreservesCanonicalHistoryAndRefusesSkippedMigration(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		name := "canonical_main_through_0054"
		if advanced {
			name = "advanced_branch_without_0054"
		}
		t.Run(name, func(t *testing.T) {
			f, req, _, _ := confirmationFixture(t, localFailureIntegrationHistory(t, advanced))
			ctx := context.Background()
			if err := f.service.billing.Grant(ctx, f.session, f.wid, "integration-grant", 100); err != nil {
				t.Fatal(err)
			}
			if err := seedHistoricalConfirmation(ctx, f, req.ID, "integration-confirm"); err != nil {
				t.Fatal(err)
			}
			snapshot := func() map[string]string {
				t.Helper()
				out := map[string]string{}
				for _, table := range []string{"creation_requests", "creation_request_bodies", "creation_video_tasks", "creation_task_events", "creation_confirmations", "creation_stages", "billing_units", "workflow_runs", "workflow_jobs", "workflow_job_results", "workflow_outbox"} {
					var raw string
					if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x)-ARRAY['execution_scope_id','execution_cycle','outcome_revision','funding_kind','repair_id','normal_task_id'] ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
						t.Fatal(err)
					}
					out[table] = raw
				}
				return out
			}
			before := snapshot()
			var history string
			if err := f.db.QueryRow(`SELECT jsonb_agg(to_jsonb(x) ORDER BY version)::text FROM schema_migrations x`).Scan(&history); err != nil {
				t.Fatal(err)
			}
			err := database.Migrate(ctx, f.db, migrations.Files)
			if advanced {
				if err == nil || !strings.Contains(err.Error(), "new migration precedes applied history: 0054_creation_local_job_failures.sql") {
					t.Fatal("skipped historical migration was silently inserted", err)
				}
				var afterHistory string
				var failureColumn bool
				if err := f.db.QueryRow(`SELECT (SELECT jsonb_agg(to_jsonb(x) ORDER BY version)::text FROM schema_migrations x),EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='creation_task_events' AND column_name='job_result_id')`).Scan(&afterHistory, &failureColumn); err != nil {
					t.Fatal(err)
				}
				if afterHistory != history || failureColumn {
					t.Fatal("rejected upgrade changed migration history or partially applied 0054")
				}
			} else {
				if err != nil {
					t.Fatal("canonical main upgrade failed", err)
				}
				if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
					t.Fatal("canonical replay", err)
				}
			}
			if !reflect.DeepEqual(before, snapshot()) {
				t.Fatal("integration migration changed existing task/billing/execution identities")
			}
			var attempts, external int
			if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_attempt_external_ids)`).Scan(&attempts, &external); err != nil || attempts != 0 || external != 0 {
				t.Fatal("migration invented external calls", attempts, external, err)
			}
		})
	}
}
