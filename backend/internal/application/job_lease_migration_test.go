package application

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

func migrationsBeforeJobLeases(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0053_" {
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
func TestJobLeaseMigrationPreservesQueuedAndRefusesUnfencedRunningHistory(t *testing.T) {
	for _, status := range []string{"queued", "running"} {
		t.Run(status, func(t *testing.T) {
			f, req, _, _ := confirmationFixture(t, migrationsBeforeJobLeases(t))
			ctx := context.Background()
			if err := f.service.billing.Grant(ctx, f.session, f.wid, "legacy-lease-grant", 100); err != nil {
				t.Fatal(err)
			}
			if err := seedHistoricalConfirmation(ctx, f, req.ID, "legacy-lease-confirm"); err != nil {
				t.Fatal(err)
			}
			if status == "running" {
				if _, err := f.db.Exec(`UPDATE workflow_jobs SET status='running'`); err != nil {
					t.Fatal(err)
				}
			}
			var before string
			if err := f.db.QueryRow(`SELECT to_jsonb(j)::text FROM workflow_jobs j`).Scan(&before); err != nil {
				t.Fatal(err)
			}
			err := database.Migrate(ctx, f.db, migrations.Files)
			if status == "running" {
				var pgerr *pgconn.PgError
				if !errors.As(err, &pgerr) || pgerr.Code != "23514" || pgerr.ConstraintName != "workflow_job_lease_shape" {
					t.Fatal("legacy execution was not refused by lease shape", err)
				}
				var after string
				var leaseColumn, applied bool
				if err := f.db.QueryRow(`SELECT to_jsonb(j)::text,EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='workflow_jobs' AND column_name='lease_owner'),EXISTS(SELECT 1 FROM schema_migrations WHERE version='0053_workflow_job_leases.sql') FROM workflow_jobs j`).Scan(&after, &leaseColumn, &applied); err != nil {
					t.Fatal(err)
				}
				if before != after || leaseColumn || applied {
					t.Fatal("refused migration rewrote execution history or partially applied")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var blank bool
			if err := f.db.QueryRow(`SELECT status='queued' AND lease_owner IS NULL AND lease_until IS NULL AND fence=0 FROM workflow_jobs`).Scan(&blank); err != nil || !blank {
				t.Fatal("queued history was assigned a fake owner", err)
			}
			job, found, err := workflowstore.NewLeases(f.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
			if err != nil || !found || job.Fence != 1 {
				t.Fatal("migrated queued job could not be acquired", job, found, err)
			}
		})
	}
}
