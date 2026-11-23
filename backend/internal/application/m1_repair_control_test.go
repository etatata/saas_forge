package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
)

// A repair closure must never become the original capability line's proof,
// even though both intentionally share the billing unit.
func TestRepairControlClosureCannotCloseOriginalCapabilityLine(t *testing.T) {
	f, p, controls, authority, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, s, p, authority, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempts[0].ID, ItemKey: authority.ID}); e != nil {
			return e
		}
		d, e := ai.StepRepairExecutionTx(ctx, s, controls, p, authority.ID, authority.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempts[0].ID, Kind: "cancel"})
		if e == nil && d.Action != "canceled" {
			return kernel.ErrConflict
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	var event string
	if e := f.db.QueryRow(`SELECT event_id::text FROM ai_execution_control_outbox WHERE attempt_id=$1 AND kind='canceled'`, attempts[0].ID).Scan(&event); e != nil {
		t.Fatal(e)
	}
	t.Run("original line ignores repair closure", func(t *testing.T) {
		if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			proof, e := aistore.New(tx).ControlLineClosure(ctx, f.wid, authority.UnitID, "image.generate")
			if e != nil {
				return e
			}
			if proof != "" {
				t.Errorf("repair closure contaminated original capability line: %s", proof)
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	})
}

// Risk maintenance must work after actor revocation, without reading private
// input, closing the original paid line, or closing an independent repair.
func TestM1RepairControlMaintainsOnlyOwnScopeAfterRevocation(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t, func(c *M1GenerationConfig) {
		c.ScriptTimeout = 10 * time.Second
		c.ImageTimeout = 10 * time.Second
		c.VideoWait = 10 * time.Second
		c.Controls.ExternalWait = 10 * time.Second
		c.Controls.RiskWait = 12 * time.Second
	})
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	delete(before, "native")
	// Technical completion can already have closed the original production lines.
	// Repair authorization adds its own zero-delta receipts but must not close a line.
	const closeActions = `SELECT COALESCE(jsonb_agg(to_jsonb(action) ORDER BY id),'[]')::text FROM billing_settlement_actions action WHERE kind='close'`
	var closesBefore string
	if e := f.db.QueryRow(closeActions).Scan(&closesBefore); e != nil {
		t.Fatal(e)
	}
	type repair struct {
		g         *m1Generator
		attempt   ai.Attempt
		authority ai.RepairExecutionAuthority
		policy    ai.ExecutionBudgetPolicy
	}
	repairs := []repair{}
	for n := 0; n < 2; n++ {
		// This fixture only records synthetic native observations; real HTTP stays closed.
		// Give the synthetic authority the same concrete model/profile as its runtime.
		business := []string{"repair-maintenance-cancel", "repair-maintenance-risk"}[n]
		_, p, controls, a, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, business, true)
		// The helper creates the child before its profile can be computed. No authority
		// has been persisted yet, so bind its real runtime profile here.
		a.ProfileDigest = m1ExecutionProfile(f.wid, a.TaskID, cfg.Models)
		repairCfg := cfg
		repairCfg.TaskID = a.TaskID
		repairCfg.RepairID = a.ID
		repairCfg.Budget = p
		g, e := newM1Generator(f.transactions, f.creation, f.service.assets, repairCfg)
		if e != nil {
			t.Fatal(e)
		}
		if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			store := aistore.New(tx)
			if e := ai.AuthorizeRepairExecutionTx(ctx, store, p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
				return e
			}
			if _, e := ai.QueueExecutionTx(ctx, store, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempts[0].ID, ItemKey: a.ID}); e != nil {
				return e
			}
			kind, micros := "cancel", int64(0)
			if n == 1 {
				kind, micros = "submit", a.Stages[0].MaxMicros
			}
			_, e := g.stepControlTx(ctx, tx, p, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempts[0].ID, Kind: kind, Micros: micros})
			if e != nil {
				return e
			}
			if n == 1 {
				at, e := store.ControlNow(ctx)
				if e != nil {
					return e
				}
				return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempts[0].ID, State: "unknown", ObservedAt: at})
			}
			return nil
		}); e != nil {
			t.Fatalf("repair %d control fixture: %v", n, e)
		}
		repairs = append(repairs, repair{g, attempts[0], a, p})
	}
	if _, e := f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	first, second := repairs[0], repairs[1]
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		origin, e := aistore.New(tx).ControlOrigin(ctx, f.wid, first.attempt.ID)
		if e != nil {
			return e
		}
		wrong := *first.g
		wrong.cfg.RepairID = second.authority.ID
		if _, _, e = wrong.controlAuthority(ctx, tx, origin); !errors.Is(e, kernel.ErrConflict) {
			t.Errorf("mismatched repair authority accepted: %v", e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := first.g.maintainControlDispositions(ctx); e != nil {
		t.Fatal("revoked repair cancellation maintenance", e)
	}
	var closure ai.ExecutionControlClosure
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		proof, e := aistore.New(tx).ControlAttemptClosure(ctx, f.wid, first.attempt.ID)
		if e != nil {
			return e
		}
		closure, e = aistore.New(tx).ControlClosure(ctx, f.wid, proof)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if e := first.g.consumeControlClosure(ctx, closure); e != nil {
		t.Fatal("repair closure replay", e)
	}
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		for n, r := range repairs {
			proof, e := aistore.New(tx).ControlAttemptClosure(ctx, f.wid, r.attempt.ID)
			if e != nil {
				return e
			}
			if n == 0 {
				if proof == "" {
					t.Error("own repair closure missing")
				} else {
					source, e := aistore.New(tx).ControlClosure(ctx, f.wid, proof)
					if e != nil {
						return e
					}
					if source.Origin.Attempt.ID != r.attempt.ID {
						t.Error("wrong repair closure proof")
					}
				}
			} else if proof != "" {
				t.Error("sibling repair inherited another closure proof")
			}
			closed, e := creationstore.New(tx, creationstore.References{}).CurrentTaskControlClosed(ctx, f.wid, r.authority.TaskID)
			if e != nil {
				return e
			}
			if closed != (n == 0) {
				t.Errorf("repair scope %d closed=%v", n, closed)
			}
			scope := m1GenerationScope{attempt: r.attempt, repair: &m1RepairScope{authority: r.authority}}
			lineErr := r.g.requireControlLineOpen(ctx, tx, scope)
			if n == 0 && !errors.Is(lineErr, errM1GenerationSuspended) {
				t.Errorf("closed repair reopened: %v", lineErr)
			}
			if n == 1 && lineErr != nil {
				t.Errorf("sibling repair inherited closure: %v", lineErr)
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	// The unknown original identity holds its slot until its own risk deadline.
	time.Sleep(12100 * time.Millisecond)
	if e := second.g.maintainControlDispositions(ctx); e != nil {
		t.Fatal("revoked repair risk maintenance", e)
	}
	if e := second.g.maintainControlDispositions(ctx); e != nil {
		t.Fatal("repair risk replay", e)
	}
	if closed, e := second.g.taskControlClosed(ctx); e != nil || !closed {
		t.Fatal("risk closure missing", closed, e)
	}
	var taskReceipts, risks, nativeCalls int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_task_control_receipts WHERE video_task_id IN ($1,$2) AND kind IN ('canceled','risk_closed')),(SELECT count(*) FROM ai_execution_control_outbox WHERE attempt_id=$3 AND kind='risk_closed'),(SELECT count(*) FROM ai_repair_execution_consumptions WHERE repair_id=$4)`, first.authority.TaskID, second.authority.TaskID, second.attempt.ID, second.authority.ID).Scan(&taskReceipts, &risks, &nativeCalls); e != nil {
		t.Fatal(e)
	}
	if taskReceipts != 2 || risks != 1 || nativeCalls != 1 {
		t.Fatal("repair maintenance escaped scope or replayed cost", taskReceipts, risks, nativeCalls)
	}
	var closesAfter string
	if e := f.db.QueryRow(closeActions).Scan(&closesAfter); e != nil || closesBefore != closesAfter {
		t.Fatal("repair maintenance changed settlement close actions", e)
	}
	after := marketingRepairFinancialSnapshot(t, f)
	delete(after, "native")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repair maintenance changed original financial facts")
	}
}

// A repair cancellation cannot leave a known terminal supplier result in an
// endless local reconciliation loop or publish it as a covered replacement.
func TestRepairControlClosesCancellationAfterAcceptedNativeResult(t *testing.T) {
	f, p, controls, a, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	attempt := attempts[0]
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, store, p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		if _, e := ai.QueueExecutionTx(ctx, store, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID}); e != nil {
			return e
		}
		if _, e := ai.StepRepairExecutionTx(ctx, store, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: a.Stages[0].MaxMicros}); e != nil {
			return e
		}
		at, e := store.ControlNow(ctx)
		if e != nil {
			return e
		}
		external := "synthetic-repair-cancel-resolution"
		if _, e = ai.RecordExternalIdentityTx(ctx, store, f.wid, attempt.ID, external, at); e != nil {
			return e
		}
		if e = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "accepted", ExternalID: external, RequestID: external, ObservedAt: at}); e != nil {
			return e
		}
		if _, e = ai.StepRepairExecutionTx(ctx, store, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "cancel"}); e != nil {
			return e
		}
		at, e = store.ControlNow(ctx)
		if e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "succeeded", ExternalID: external, RequestID: external, ObservedAt: at})
	}); e != nil {
		t.Fatal(e)
	}
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		pending, e := store.ListPendingTaskControls(ctx, f.wid, a.TaskID, p.Reference)
		if e != nil {
			return e
		}
		if len(pending) != 1 || pending[0].Attempt.ID != attempt.ID {
			t.Error("metadata maintenance missed resolved repair cancellation")
		}
		d, e := ai.StepRepairExecutionTx(ctx, store, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "advance"})
		if e != nil {
			return e
		}
		if d.Action != "canceled" || d.AllowPublish || d.AllowCharge || d.HoldSlot {
			t.Errorf("resolved repair cancellation remained publishable: %+v", d)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	var closures, reservations int
	var native string
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_control_outbox WHERE attempt_id=$1 AND kind='canceled'),(SELECT count(*) FROM ai_execution_reservations WHERE attempt_id=$1),(SELECT state FROM ai_submission_observations WHERE attempt_id=$1 ORDER BY sequence DESC LIMIT 1)`, attempt.ID).Scan(&closures, &reservations, &native); e != nil || closures != 1 || reservations != 1 || native != "succeeded" {
		t.Fatal("repair cancellation rewrote supplier or cost evidence", closures, reservations, native, e)
	}
}
