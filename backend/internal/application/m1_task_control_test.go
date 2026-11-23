package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestM1TaskClosureReleasesUnusedDownstreamAndNotifiesWithoutNativeFailure(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixture(t)
	time.Sleep(1600 * time.Millisecond)
	if e := g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	var status, native string
	var reserved, charged int64
	var results, receipts int
	if e := f.db.QueryRow(`SELECT t.status,(SELECT reserved FROM billing_wallets WHERE workspace_id=t.workspace_id),(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions),(SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1),(SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM creation_task_control_receipts) FROM creation_video_tasks t WHERE t.id=$1`, g.cfg.TaskID).Scan(&status, &reserved, &charged, &native, &results, &receipts); e != nil {
		t.Fatal(e)
	}
	if status != "failed" || reserved != 0 || charged != 0 || native != "unknown" || results != 0 || receipts != 2 {
		t.Fatal("business closure fabricated native failure or stranded unused budget", status, reserved, charged, native, results, receipts)
	}
	var event string
	if e := f.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events WHERE control_kind='risk_closed'`).Scan(&event); e != nil {
		t.Fatal(e)
	}
	reason := "RISK_CLOSED"
	if e := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		page, err := creationreadmodel.TaskQueries(tx).ListTasks(context.Background(), creation.TaskListQuery{
			WorkspaceID: f.wid, Filters: creation.TaskFilters{TaskID: &g.cfg.TaskID, FailureReason: &reason}, Limit: 2,
		})
		if err == nil && (len(page.Items) != 1 || page.Items[0].ID != g.cfg.TaskID) {
			t.Fatalf("failure reason filter omitted the verified execution control closure: %+v", page.Items)
		}
		return err
	}); e != nil {
		t.Fatal(e)
	}
	notifications := NewTaskNotifications(f.transactions)
	first, e := notifications.Deliver(context.Background(), f.wid, event)
	if e != nil || first.Source.Kind != "closed" || first.Outcome != "delivered" {
		t.Fatal(first, e)
	}
	again, e := notifications.Deliver(context.Background(), f.wid, event)
	if e != nil || again.ID != first.ID {
		t.Fatal("closed notification duplicated", again, e)
	}
}

func TestM1TaskTimeoutWarnsAndKeepsRunningUntilRiskClosure(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixtureWithRisk(t, 10*time.Second)
	time.Sleep(1050 * time.Millisecond)
	if e := g.reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	var status, native, event string
	var charged, released int64
	if e := f.db.QueryRow(`SELECT t.status,(SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1),(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions),(SELECT COALESCE(sum(released),0) FROM billing_settlement_actions) FROM creation_video_tasks t WHERE id=$1`, g.cfg.TaskID).Scan(&status, &native, &charged, &released); e != nil {
		t.Fatal(e)
	}
	if status != "running" || native != "unknown" || charged != 0 || released != 0 {
		t.Fatal("warning was treated as native/financial closure", status, native, charged, released)
	}
	if e := f.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events WHERE control_kind='business_timeout'`).Scan(&event); e != nil {
		t.Fatal(e)
	}
	receipt, e := NewTaskNotifications(f.transactions).Deliver(context.Background(), f.wid, event)
	if e != nil || receipt.Source.Kind != "delayed" || receipt.Outcome != "delivered" {
		t.Fatal(receipt, e)
	}
}

func TestM1TaskClosureTaskEventAndUnusedFrontierRollbackTogether(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixture(t)
	time.Sleep(1600 * time.Millisecond)
	if _, e := f.db.Exec(`CREATE FUNCTION test_task_receipt_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.kind='risk_closed' THEN RAISE EXCEPTION 'synthetic task receipt failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER test_task_receipt_fail BEFORE INSERT ON creation_task_control_receipts FOR EACH ROW EXECUTE FUNCTION test_task_receipt_fail()`); e != nil {
		t.Fatal(e)
	}
	if e := g.reconcile(context.Background()); e == nil || !strings.Contains(e.Error(), "synthetic task receipt") {
		t.Fatal(e)
	}
	var actions, frontiers, closed int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM billing_control_frontier_closures),(SELECT count(*) FROM creation_task_outcome_events WHERE control_kind='risk_closed')`).Scan(&actions, &frontiers, &closed); e != nil || actions != 1 || frontiers != 0 || closed != 0 {
		t.Fatal(actions, frontiers, closed, e)
	}
	if _, e := f.db.Exec(`DROP TRIGGER test_task_receipt_fail ON creation_task_control_receipts`); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 2; n++ {
		if e := g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
			t.Fatal(e)
		}
	}
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM billing_control_frontier_closures),(SELECT count(*) FROM creation_task_outcome_events WHERE control_kind='risk_closed')`).Scan(&actions, &frontiers, &closed); e != nil || actions != 3 || frontiers != 2 || closed != 1 {
		t.Fatal(actions, frontiers, closed, e)
	}
	// No native permit can spend a locally released downstream line.
	e := g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		b, _, e := billingstore.New(tx).ReadMarketingBudget(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, false)
		if e != nil {
			return e
		}
		line, e := m1StageLine(b.Lines, "image.generate")
		if e != nil {
			return e
		}
		return g.requireControlLineOpen(ctx, tx, m1GenerationScope{line: line, attempt: ai.Attempt{AttemptInput: ai.AttemptInput{WorkspaceID: f.wid, UnitID: b.BaseUnitID}}})
	})
	if !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal("released image line gained native authority", e)
	}
}

func TestM1TaskOldPreviewDispositionCannotCloseNewProductionScope(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixtureWithRisk(t, 5*time.Second)
	ctx := context.Background()
	content := storyboardContent()
	content.Shots = content.Shots[:1]
	content.DurationMs = "6000"
	content.Shots[0].EndMs = "6000"
	content.Shots[0].Dialogue = "商品介绍"
	doc, e := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if e != nil {
		t.Fatal(e)
	}
	doc, e = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if e != nil {
		t.Fatal(e)
	}
	// Historical production could be recorded while the prior preview was
	// still unresolved. Seed that receipt without relaxing current admission.
	var released workflow.StoryboardProduction
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, g.cfg.TaskID, true)
		if err != nil || !found {
			if err != nil {
				return err
			}
			return kernel.ErrNotFound
		}
		snapshot, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		released, err = workflow.ReleaseStoryboardTx(ctx, workflowstore.New(tx), workflow.StoryboardProduction{
			WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: g.cfg.TaskID, BudgetID: budget.ID,
			Revision: doc.Revision, Digest: doc.Digest, Snapshot: snapshot,
		}, budget.BaseUnitID, f.now(), workflow.StoryboardAction{
			ActorID: f.session.UserID, KeyDigest: strings.Repeat("a", 64), RequestDigest: strings.Repeat("b", 64),
		})
		if err != nil {
			return err
		}
		return registerTaskExecutionTx(ctx, tx, f.wid, released.JobID, "production")
	})
	if e != nil {
		t.Fatal(e)
	}
	time.Sleep(5100 * time.Millisecond)
	if e = g.reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	var stale, frontiers int
	var scope, status string
	if e = f.db.QueryRow(`SELECT execution_scope_id::text,status,(SELECT count(*) FROM creation_task_control_receipts WHERE outcome='stale'),(SELECT count(*) FROM billing_control_frontier_closures) FROM creation_video_tasks WHERE id=$1`, g.cfg.TaskID).Scan(&scope, &status, &stale, &frontiers); e != nil || scope != released.JobID || status != "queued" || stale != 2 || frontiers != 0 {
		t.Fatal(scope, status, stale, frontiers, e)
	}
}

func TestM1TaskFrontierNeverRefundsAnAlreadyChargedLine(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixture(t)
	var charge int64
	e := g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		bill := billingstore.New(tx)
		b, _, e := bill.ReadMarketingBudget(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, false)
		if e != nil {
			return e
		}
		line, e := m1StageLine(b.Lines, "image.generate")
		if e != nil {
			return e
		}
		quote, e := bill.GenerationQuoteID(ctx, f.wid, b.BaseUnitID)
		if e != nil {
			return e
		}
		id := kernel.NewID()
		receipt, e := billing.New(nil, g.cfg.Clock).ApplySettlementTx(ctx, bill, f.wid, quote, line.Key, id, id, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return billing.SettlementFact{Kind: "complete", Reason: "initial", PolicyVersion: billing.M1SettlementPolicy, ProofID: id, LogicalUnitID: kernel.NewID(), OutputID: kernel.NewID(), OutputDigest: strings.Repeat("a", 64), Quantity: "1", RepairScopeID: kernel.NewID()}, nil
		})
		charge = receipt.Charged
		return e
	})
	if e != nil || charge <= 0 {
		t.Fatal(charge, e)
	}
	time.Sleep(1600 * time.Millisecond)
	if e = g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	var charged, returned int64
	var frontiers int
	if e = f.db.QueryRow(`SELECT COALESCE(sum(charged),0),COALESCE(sum(returned),0),(SELECT count(*) FROM billing_control_frontier_closures) FROM billing_settlement_actions`).Scan(&charged, &returned, &frontiers); e != nil || charged != charge || returned != 0 || frontiers != 1 {
		t.Fatal(charged, returned, frontiers, e)
	}
	// Force a fabricated frontier for that charged line: the deferred source guard rejects it.
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		bill := billingstore.New(tx)
		b, _, e := bill.ReadMarketingBudget(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, false)
		if e != nil {
			return e
		}
		line, e := m1StageLine(b.Lines, "image.generate")
		if e != nil {
			return e
		}
		signals, e := aistore.New(tx).ListTaskControlSignals(ctx, f.wid, g.cfg.TaskID, g.cfg.Budget.Reference)
		if e != nil {
			return e
		}
		tasks := creationstore.New(tx, creationstore.References{})
		task, e := tasks.ReadTaskOutcome(ctx, f.wid, g.cfg.TaskID)
		if e != nil {
			return e
		}
		for _, c := range signals {
			if c.Kind != "risk_closed" {
				continue
			}
			return bill.InsertControlFrontierClosure(ctx, billing.ControlFrontierClosure{ID: kernel.NewID(), WorkspaceID: f.wid, UnitID: b.BaseUnitID, LineKey: line.Key, CapabilityCode: line.CapabilityCode, SourceEventID: c.ID, TaskID: g.cfg.TaskID, ScopeID: task.ScopeID, Cycle: task.Cycle})
		}
		return kernel.ErrNotFound
	})
	if e == nil {
		t.Fatal("fabricated frontier accepted")
	}
}

func TestM1TaskSubmittedCancellationOnlyWarns(t *testing.T) {
	f, _, g, _, in := m1ClosingFixtureWithRisk(t, 10*time.Second)
	e := g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		store := aistore.New(tx)
		a, found, e := store.FindAttempt(ctx, f.wid, in.Job.JobID, 1)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		_, e = ai.StepExecutionTx(ctx, store, *g.cfg.Controls, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, Kind: "cancel"})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = g.reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	var status, event string
	var released int64
	if e = f.db.QueryRow(`SELECT t.status,e.id::text,(SELECT COALESCE(sum(released),0) FROM billing_settlement_actions) FROM creation_video_tasks t JOIN creation_task_outcome_events e ON e.video_task_id=t.id WHERE t.id=$1 AND e.control_kind='cancel_requested'`, g.cfg.TaskID).Scan(&status, &event, &released); e != nil || status != "running" || released != 0 {
		t.Fatal(status, released, e)
	}
	r, e := NewTaskNotifications(f.transactions).Deliver(context.Background(), f.wid, event)
	if e != nil || r.Source.Kind != "cancel_requested" || r.Outcome != "delivered" {
		t.Fatal(r, e)
	}
}

func TestM1TaskReleasedFrontierCannotBeConfirmedAgain(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixture(t)
	time.Sleep(1600 * time.Millisecond)
	if e := g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	ctx := context.Background()
	content := storyboardContent()
	content.DurationMs = "6000"
	content.Shots[0].EndMs = "6000"
	doc, e := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if e != nil {
		t.Fatal(e)
	}
	doc, e = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: g.cfg.TaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "reuse-closed-frontier"}); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("closed line accepted production confirmation", e)
	}
	var releases int
	var reserved, charged int64
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_storyboard_releases),(SELECT reserved FROM billing_wallets),(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions)`).Scan(&releases, &reserved, &charged); e != nil || releases != 0 || reserved != 0 || charged != 0 {
		t.Fatal(releases, reserved, charged, e)
	}
}

func TestM1TaskControlMaintenanceRespectsMerchantWorkspaceBeforeWalletOrder(t *testing.T) {
	for _, mode := range []string{"own-line", "unused-frontier"} {
		t.Run(mode, func(t *testing.T) {
			f, _, g, _, _ := m1ClosingFixture(t)
			time.Sleep(1600 * time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
				origins, e := aistore.New(tx).ListPendingTaskControls(ctx, f.wid, g.cfg.TaskID, g.cfg.Budget.Reference)
				if e != nil {
					return e
				}
				for _, o := range origins {
					if _, e = ai.StepExecutionTx(ctx, aistore.New(tx), *g.cfg.Controls, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: o.Attempt.ID, Kind: "advance"}); e != nil {
						return e
					}
				}
				return nil
			}); e != nil {
				t.Fatal(e)
			}
			var closure ai.ExecutionControlClosure
			if e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
				events, e := aistore.New(tx).ListTaskControlSignals(ctx, f.wid, g.cfg.TaskID, g.cfg.Budget.Reference)
				if e != nil {
					return e
				}
				for _, c := range events {
					if c.Kind == "risk_closed" {
						closure = c
						return nil
					}
				}
				return kernel.ErrNotFound
			}); e != nil {
				t.Fatal(e)
			}
			if mode == "unused-frontier" {
				if e := g.consumeControlClosure(ctx, closure); e != nil {
					t.Fatal(e)
				}
			}
			merchant, e := f.db.BeginTx(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer merchant.Rollback()
			var pid int
			if e = merchant.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM workspaces WHERE id=$1 FOR UPDATE`, f.wid).Scan(&pid); e != nil {
				t.Fatal(e)
			}
			done := make(chan error, 1)
			go func() {
				if mode == "own-line" {
					done <- g.consumeControlClosure(ctx, closure)
				} else {
					done <- g.consumeTaskControl(ctx, closure)
				}
			}()
			waitNotificationBlock(t, ctx, f.db, pid)
			// A normal merchant already holds the workspace before taking these locks.
			if _, e = creationstore.New(merchant, creationstore.References{}).LockTaskProject(ctx, f.wid, g.cfg.TaskID); e != nil {
				t.Fatal("maintenance inverted project/workspace", e)
			}
			if e = billingstore.New(merchant).LockWallet(ctx, f.wid); e != nil {
				t.Fatal("maintenance inverted wallet/workspace", e)
			}
			if e = merchant.Rollback(); e != nil {
				t.Fatal(e)
			}
			if e = <-done; e != nil {
				t.Fatal("maintenance failed after merchant released workspace", e)
			}
		})
	}
}
