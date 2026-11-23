package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
)

func TestExecutionBudgetPersistsAndDoesNotBorrowAnotherAccountBudget(t *testing.T) {
	f, in := attemptFixture(t)
	a, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	p := ai.ExecutionBudgetPolicy{Reference: "budget-account-test", LimitMicros: 50000000, InitialMicros: 400542, MaxCalls: 8, InitialCalls: 3, AccountSlots: 1, Provider: a.Selection.Provider, AccountRef: "different-account", Region: a.Selection.Region}
	ctx := context.Background()
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ReserveExecutionTx(ctx, aistore.New(tx), p, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: a.ID, Reference: p.Reference, Micros: 3600000})
	})
	if e == nil {
		t.Fatal("reservation borrowed another provider account budget")
	}
	p.AccountRef = a.Selection.AccountRef
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if e := ai.ReserveExecutionTx(ctx, store, p, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: a.ID, Reference: p.Reference, Micros: 3600000}); e != nil {
			return e
		}
		_, e := ai.BeginSubmissionTx(ctx, store, f.wid, a.ID, f.now())
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	in.Number = 2
	second, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ReserveExecutionTx(ctx, aistore.New(tx), p, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: second.ID, Reference: p.Reference, Micros: 3600000})
	})
	if !errors.Is(e, ai.ErrAccountOccupied) {
		t.Fatal("occupied provider slot released", e)
	}
	var used int64
	if e = f.db.QueryRow(`SELECT sum(micros) FROM ai_execution_reservations`).Scan(&used); e != nil || used != 3600000 {
		t.Fatal("failed reservation changed budget", used, e)
	}
}

func TestExecutionBudgetCannotRaiseGlobalAccountCapacityWithNewReference(t *testing.T) {
	f, in := attemptFixture(t)
	a, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	p := ai.ExecutionBudgetPolicy{Reference: "budget-capacity-a", LimitMicros: 50000000, MaxCalls: 8, AccountSlots: 1, Provider: a.Selection.Provider, AccountRef: a.Selection.AccountRef, Region: a.Selection.Region}
	ctx := context.Background()
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if e := ai.ReserveExecutionTx(ctx, store, p, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: a.ID, Reference: p.Reference, Micros: 3600000}); e != nil {
			return e
		}
		if _, e := ai.BeginSubmissionTx(ctx, store, f.wid, a.ID, f.now()); e != nil {
			return e
		}
		if _, e := ai.RecordExternalIdentityTx(ctx, store, f.wid, a.ID, "capacity-test", f.now()); e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: "accepted", ExternalID: "capacity-test", ObservedAt: f.now()})
	})
	if e != nil {
		t.Fatal(e)
	}
	in.Number = 2
	b, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	p.Reference = "budget-capacity-b"
	p.AccountSlots = 2
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ReserveExecutionTx(ctx, aistore.New(tx), p, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: b.ID, Reference: p.Reference, Micros: 3600000})
	})
	if e == nil {
		t.Fatal("new budget bypassed canonical account capacity")
	}
}
