package usecase

import (
	"context"
	"testing"

	"saasforge.local/backend/internal/ai/execution"
	"saasforge.local/backend/internal/ai/provider"
)

func TestStartReservesCreditsPersistsRunAndEnqueuesIdempotently(t *testing.T) {
	repo := &memoryRuns{}
	credits := &memoryCredits{}
	queue := &memoryQueue{}
	service := NewService(repo, credits, queue, provider.NewRegistry(provider.OpenRouter()))

	run, err := service.Start(context.Background(), StartRequest{WorkspaceID: "workspace-1", Capability: "text", Provider: "openrouter", Credits: 3, IdempotencyKey: "request-1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != execution.Queued || credits.reserved != 3 || len(queue.jobs) != 1 {
		t.Fatalf("unexpected start state: %#v, credits=%d, jobs=%d", run, credits.reserved, len(queue.jobs))
	}
}

type memoryRuns struct{ run execution.Run }

func (m *memoryRuns) Create(_ context.Context, run execution.Run) error       { m.run = run; return nil }
func (m *memoryRuns) Find(_ context.Context, _ string) (execution.Run, error) { return m.run, nil }
func (m *memoryRuns) Update(_ context.Context, run execution.Run) error       { m.run = run; return nil }

type memoryCredits struct{ reserved int64 }

func (m *memoryCredits) Reserve(_ context.Context, _ string, amount int64, _ string) (Reservation, error) {
	m.reserved += amount
	return Reservation{ID: "reservation-1", Amount: amount}, nil
}
func (m *memoryCredits) Settle(context.Context, Reservation, int64) error { return nil }
func (m *memoryCredits) Release(context.Context, Reservation) error       { return nil }

type memoryQueue struct{ jobs []Job }

func (m *memoryQueue) Enqueue(_ context.Context, job Job) error {
	m.jobs = append(m.jobs, job)
	return nil
}
