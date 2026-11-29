package ai

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/kernel"
	"strings"
	"testing"
)

type amendmentMemory struct {
	budgetMemory
	amendments map[string]ExecutionBudgetAmendment
}

func (m *amendmentMemory) FindBudgetAmendment(_ context.Context, id string) (ExecutionBudgetAmendment, bool, error) {
	a, ok := m.amendments[id]
	return a, ok, nil
}
func (m *amendmentMemory) InsertBudgetAmendment(_ context.Context, a ExecutionBudgetAmendment) error {
	m.amendments[a.ID] = a
	return nil
}
func TestBudgetAmendmentUsesAbsoluteCallCapAndPreservesMoney(t *testing.T) {
	p := ExecutionBudgetPolicy{ProfileDigest: strings.Repeat("a", 64), Reference: "m1-validation", LimitMicros: 50000000, InitialMicros: 1600542, InitialCalls: 4, MaxCalls: 8, AccountSlots: 1, Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing"}
	m := &amendmentMemory{budgetMemory: budgetMemory{configured: true, policy: p, used: ExecutionBudgetUsage{Calls: 7, Micros: 5600542}}, amendments: map[string]ExecutionBudgetAmendment{}}
	a := ExecutionBudgetAmendment{ID: kernel.NewID(), Reference: p.Reference, ExpectedCalls: 7, MaxCalls: 9, EvidenceDigest: strings.Repeat("b", 64), Reason: "product-facts-revalidation-v2"}
	if e := AmendExecutionBudgetTx(context.Background(), m, p, a); e != nil {
		t.Fatal(e)
	}
	if e := AmendExecutionBudgetTx(context.Background(), m, p, a); e != nil || len(m.amendments) != 1 {
		t.Fatal("replay", e)
	}
	a.ID = kernel.NewID()
	a.MaxCalls = 10
	if e := AmendExecutionBudgetTx(context.Background(), m, p, a); !errors.Is(e, kernel.ErrInvalid) {
		t.Fatal("expanded beyond two calls", e)
	}
	a.MaxCalls = 10
	a.ExpectedCalls = 8
	if e := AmendExecutionBudgetTx(context.Background(), m, p, a); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("stale usage", e)
	}
	if m.policy.LimitMicros != 50000000 || m.used.Micros != 5600542 || m.used.Calls != 7 {
		t.Fatal("history reset")
	}
}
