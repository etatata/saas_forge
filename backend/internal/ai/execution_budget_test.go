package ai

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"errors"
	"testing"
)

type budgetMemory struct {
	policy     ExecutionBudgetPolicy
	configured bool
	used       ExecutionBudgetUsage
	holds      map[string]ExecutionReservation
	slots      int
	unknown    bool
}

func (m *budgetMemory) LockExecutionBudget(_ context.Context, p ExecutionBudgetPolicy) (ExecutionBudgetPolicy, ExecutionBudgetUsage, error) {
	if !m.configured {
		m.policy = p
		m.used = ExecutionBudgetUsage{Micros: p.InitialMicros, Calls: p.InitialCalls}
		m.configured = true
	}
	return m.policy, m.used, nil
}
func (m *budgetMemory) FindExecutionReservation(_ context.Context, wid, id string) (ExecutionReservation, bool, error) {
	r, ok := m.holds[id]
	return r, ok, nil
}
func (m *budgetMemory) AccountExecutionOccupancy(context.Context, string, string, string) (int, bool, error) {
	return m.slots, m.unknown, nil
}
func (m *budgetMemory) InsertExecutionReservation(_ context.Context, r ExecutionReservation) error {
	m.holds[r.AttemptID] = r
	m.used.Micros += r.Micros
	m.used.Calls++
	return nil
}
func TestExecutionBudgetStopsAtConservativeMoneyAndCallLimits(t *testing.T) {
	ctx := context.Background()
	m := &budgetMemory{holds: map[string]ExecutionReservation{}}
	p := ExecutionBudgetPolicy{Reference: "m1-validation-20261114", LimitMicros: 50000000, InitialMicros: 400542, MaxCalls: 5, InitialCalls: 3, AccountSlots: 1, Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing"}
	wid := kernel.NewID()
	a := kernel.NewID()
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: wid, AttemptID: a, Reference: p.Reference, Micros: 200000}); e != nil {
		t.Fatal(e)
	}
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: wid, AttemptID: a, Reference: p.Reference, Micros: 200000}); e != nil || m.used.Calls != 4 {
		t.Fatal("replay spent twice", e)
	}
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: wid, AttemptID: kernel.NewID(), Reference: p.Reference, Micros: 49500000}); !errors.Is(e, ErrExecutionBudget) {
		t.Fatal("money cap exceeded", e)
	}
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: wid, AttemptID: kernel.NewID(), Reference: p.Reference, Micros: 3600000}); e != nil {
		t.Fatal(e)
	}
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: wid, AttemptID: kernel.NewID(), Reference: p.Reference, Micros: 1}); !errors.Is(e, ErrExecutionBudget) {
		t.Fatal("call cap exceeded", e)
	}
}
func TestExecutionBudgetDoesNotReleaseUnknownSlotOrChangeFrozenLimits(t *testing.T) {
	ctx := context.Background()
	m := &budgetMemory{holds: map[string]ExecutionReservation{}}
	p := ExecutionBudgetPolicy{Reference: "m1-test", LimitMicros: 50000000, MaxCalls: 5, AccountSlots: 1, Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing"}
	r := ExecutionReservation{WorkspaceID: kernel.NewID(), AttemptID: kernel.NewID(), Reference: p.Reference, Micros: 200000}
	m.unknown = true
	if e := ReserveExecutionTx(ctx, m, p, r); !errors.Is(e, ErrAccountOccupied) {
		t.Fatal("unknown slot reused", e)
	}
	m.unknown = false
	m.slots = 1
	if e := ReserveExecutionTx(ctx, m, p, r); !errors.Is(e, ErrAccountOccupied) {
		t.Fatal("concurrent account limit ignored", e)
	}
	m.slots = 0
	p.LimitMicros++
	if e := ReserveExecutionTx(ctx, m, p, r); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("budget changed after initialization", e)
	}
}
