package application

import (
	"context"
	"database/sql"
	billingstore "dianying.local/backend/internal/billing/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"testing"
)

type boundConfirmationTransaction struct {
	tx    *sql.Tx
	owner WorkspaceTransactions
}

func (b boundConfirmationTransaction) WithWorkspaceTx(ctx context.Context, _ identity.Session, _ string, fn func(*sql.Tx) error) error {
	return fn(b.tx)
}

func checkConfirmationFailureAtomicity(t *testing.T, f admissionFixture, req QuoteRequest) {
	t.Helper()
	tables := []string{"creation_video_tasks", "creation_task_events", "billing_units", "billing_wallets", "billing_reservations", "billing_credit_grant_lots", "billing_credit_allocations", "billing_ledger", "billing_ledger_allocations", "billing_transaction_groups", "billing_dispatch_outbox", "workflow_runs", "workflow_jobs", "workflow_outbox", "workflow_submissions", "workflow_submission_receipts"}
	snapshot := func() string {
		t.Helper()
		facts := map[string]json.RawMessage{}
		for _, table := range tables {
			var raw []byte
			if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb) FROM ` + table + ` t`).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			facts[table] = raw
		}
		raw, err := json.Marshal(facts)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	beforeLegacy := snapshot()
	rollbackLegacy := errors.New("rollback synthetic upgrade state")
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		unit, err := f.service.billing.ConfirmQuoteTx(context.Background(), billingstore.New(tx), f.wid, req.ID, f.now)
		if err != nil {
			return err
		}
		intent, err := f.creation.RequireCurrentConfirmationTx(context.Background(), creationstore.New(tx, creationstore.References{}), f.wid, f.project, req.ConfirmationID)
		if err != nil {
			return err
		}
		var openUnit string
		if err := tx.QueryRow(`SELECT id::text FROM billing_units WHERE business_key='quote:alternative-quote'`).Scan(&openUnit); err != nil {
			return err
		}
		for _, failure := range []string{"type", "workspace", "task", "stage", "revision", "open_quote", "null_confirmation"} {
			if _, err := tx.Exec(`SAVEPOINT invalid_run`); err != nil {
				return err
			}
			wid, task, stage, kind, targetUnit, revision := f.wid, intent.VideoTaskID, intent.Stage, intent.WorkflowType, unit, int64(0)
			var confirmation any = req.ConfirmationID
			switch failure {
			case "type":
				kind = "other_workflow"
			case "workspace":
				wid = kernel.NewID()
			case "task":
				task = kernel.NewID()
			case "stage":
				stage = "other_stage"
			case "revision":
				revision = 99
			case "open_quote":
				targetUnit = openUnit
			case "null_confirmation":
				confirmation = nil
			}
			_, err = tx.Exec(`INSERT INTO workflow_runs(id,workspace_id,project_id,video_task_id,request_id,confirmation_id,billing_unit_id,workflow_type,stage,project_revision,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, kernel.NewID(), wid, f.project, task, intent.RequestID, confirmation, targetUnit, kind, stage, revision, f.now())
			var pgerr *pgconn.PgError
			want := "23503"
			if failure == "null_confirmation" {
				want = "23502"
			}
			if !errors.As(err, &pgerr) || pgerr.Code != want {
				t.Fatalf("invalid %s execution identity accepted or failed incorrectly: %v", failure, err)
			}
			if _, err := tx.Exec(`ROLLBACK TO SAVEPOINT invalid_run`); err != nil {
				return err
			}
			if _, err := tx.Exec(`RELEASE SAVEPOINT invalid_run`); err != nil {
				return err
			}
		}
		if err := workflow.SubmitTx(context.Background(), workflowstore.New(tx), f.wid, f.project, 0, unit, "legacy-receipt"); err != nil {
			return err
		}
		bound := *f.service
		bound.transactions = boundConfirmationTransaction{tx: tx, owner: f.transactions}
		if err := bound.ConfirmQuoteAndSubmit(context.Background(), f.session, f.wid, f.project, req.ID, "legacy-receipt"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("incomplete upgraded receipt reported success: %v", err)
		}
		run, err := workflow.StartRunTx(context.Background(), workflowstore.New(tx), workflow.RunInput{RequestID: intent.RequestID, WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: intent.VideoTaskID, ConfirmationID: req.ConfirmationID, UnitID: unit, WorkflowType: intent.WorkflowType, Stage: intent.Stage, ProjectRevision: 0}, f.now())
		if err != nil {
			return err
		}
		for _, failure := range []string{"task", "unit", "run", "null_confirmation", "null_run", "null_actor", "rejected_with_run", "null_action_digest"} {
			if _, err := tx.Exec(`SAVEPOINT invalid_outcome`); err != nil {
				return err
			}
			var task, confirmation, targetUnit, targetRun, actor, action any = intent.VideoTaskID, req.ConfirmationID, unit, run.ID, f.session.UserID, nil
			var reason any = nil
			kind := "stage_queued"
			want := "23503"
			switch failure {
			case "task":
				task = kernel.NewID()
			case "unit":
				targetUnit = openUnit
			case "run":
				targetRun = kernel.NewID()
			case "null_confirmation":
				confirmation = nil
				want = "23514"
			case "null_run":
				targetRun = nil
				want = "23514"
			case "null_actor":
				actor = nil
				want = "23514"
			case "rejected_with_run":
				kind = "confirmation_rejected"
				reason = "INSUFFICIENT_CREDITS"
				action = "0000000000000000000000000000000000000000000000000000000000000000"
				want = "23514"
			case "null_action_digest":
				kind = "confirmation_rejected"
				reason = "INSUFFICIENT_CREDITS"
				targetRun = nil
				want = "23514"
			}
			_, err := tx.Exec(`INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,reason_code,occurred_at,recorded_at,confirmation_id,billing_unit_id,run_id,actor_id,action_digest) VALUES($1,$2,$3,$4,$5,$6,$6,$7,$8,$9,$10,$11)`, kernel.NewID(), f.wid, task, kind, reason, f.now(), confirmation, targetUnit, targetRun, actor, action)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != want {
				t.Fatalf("invalid %s outcome accepted or failed incorrectly: %v", failure, err)
			}
			if _, err := tx.Exec(`ROLLBACK TO SAVEPOINT invalid_outcome`); err != nil {
				return err
			}
			if _, err := tx.Exec(`RELEASE SAVEPOINT invalid_outcome`); err != nil {
				return err
			}
		}
		if err := bound.ConfirmQuoteAndSubmit(context.Background(), f.session, f.wid, f.project, req.ID, "legacy-receipt"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("receipt without queued outcome reported success: %v", err)
		}
		return rollbackLegacy
	})
	if !errors.Is(err, rollbackLegacy) || snapshot() != beforeLegacy {
		t.Fatal("upgrade probe changed facts", err)
	}
	for _, missing := range []string{"job", "outbox", "queued_event"} {
		t.Run("commit_without_"+missing, func(t *testing.T) {
			before := snapshot()
			err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
				intent, err := f.creation.RequireCurrentConfirmationTx(context.Background(), creationstore.New(tx, creationstore.References{}), f.wid, f.project, req.ConfirmationID)
				if err != nil {
					return err
				}
				unit, err := f.service.billing.ConfirmQuoteTx(context.Background(), billingstore.New(tx), f.wid, req.ID, f.now)
				if err != nil {
					return err
				}
				row := workflow.Run{RunInput: workflow.RunInput{RequestID: intent.RequestID, WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: intent.VideoTaskID, ConfirmationID: req.ConfirmationID, UnitID: unit, WorkflowType: intent.WorkflowType, Stage: intent.Stage, ProjectRevision: 0}, ID: kernel.NewID(), JobID: kernel.NewID(), CreatedAt: f.now()}
				store := workflowstore.New(tx)
				if err := store.InsertRun(context.Background(), row); err != nil {
					return err
				}
				if missing != "job" {
					if err := store.InsertStartJob(context.Background(), row); err != nil {
						return err
					}
				}
				if missing == "queued_event" {
					return store.AppendRunReady(context.Background(), row)
				}
				return nil
			})
			var pgerr *pgconn.PgError
			want := "WORKFLOW_INITIAL_RUN_INCOMPLETE"
			if missing == "queued_event" {
				want = "CREATION_QUEUED_OUTCOME_REQUIRED"
			}
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != want {
				t.Fatalf("incomplete execution committed: %v", err)
			}
			if snapshot() != before {
				t.Fatal("commit-time failure left partial billing/execution")
			}
		})
	}
	for _, table := range []string{"billing_units", "billing_wallets", "billing_reservations", "billing_credit_grant_lots", "billing_credit_allocations", "billing_transaction_groups", "billing_ledger", "billing_ledger_allocations", "billing_dispatch_outbox", "workflow_runs", "workflow_jobs", "workflow_outbox", "workflow_submissions", "workflow_submission_receipts", "creation_video_tasks", "creation_task_events"} {
		t.Run("rollback_"+table, func(t *testing.T) {
			before := snapshot()
			trigger := `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE INSERT ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION fail_confirmation_write()`
			if table == "billing_units" {
				trigger = `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE UPDATE ON billing_units FOR EACH ROW WHEN (NEW.quote_status='confirmed') EXECUTE FUNCTION fail_confirmation_write()`
			}
			if table == "billing_wallets" {
				trigger = `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE UPDATE ON billing_wallets FOR EACH ROW WHEN(NEW.reserved>OLD.reserved) EXECUTE FUNCTION fail_confirmation_write()`
			}
			if table == "billing_credit_grant_lots" {
				trigger = `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE UPDATE ON billing_credit_grant_lots FOR EACH ROW WHEN(NEW.available_amount<OLD.available_amount) EXECUTE FUNCTION fail_confirmation_write()`
			}
			if table == "creation_video_tasks" {
				trigger = `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE UPDATE ON creation_video_tasks FOR EACH ROW WHEN (NEW.status='queued') EXECUTE FUNCTION fail_confirmation_write()`
			}
			if table == "creation_task_events" {
				trigger = `CREATE FUNCTION fail_confirmation_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test confirmation write failed'; END $$; CREATE TRIGGER fail_confirmation_write BEFORE INSERT ON creation_task_events FOR EACH ROW WHEN (NEW.kind='stage_queued') EXECUTE FUNCTION fail_confirmation_write()`
			}
			if _, err := f.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := f.db.Exec(`DROP FUNCTION fail_confirmation_write() CASCADE`); err != nil {
					t.Error(err)
				}
			})
			err := f.service.ConfirmQuoteAndSubmit(context.Background(), f.session, f.wid, f.project, req.ID, "atomic-confirm")
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "test confirmation write failed" {
				t.Fatalf("did not reach %s failure: %v", table, err)
			}
			if after := snapshot(); after != before {
				t.Fatal("confirmation failure changed billing or execution facts")
			}
		})
	}
}

func (b boundConfirmationTransaction) RevalidateWorkspaceTx(ctx context.Context, tx *sql.Tx, s identity.Session, wid string) error {
	return b.owner.RevalidateWorkspaceTx(ctx, tx, s, wid)
}
