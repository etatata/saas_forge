package workflow

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type runMemory struct {
	runs     map[string]Run
	jobs     map[string]string
	events   map[string]string
	jobError error
}

func (m *runMemory) LockUnit(context.Context, string) error { return nil }
func (m *runMemory) FindRun(_ context.Context, wid, intent string) (Run, bool, error) {
	r, ok := m.runs[wid+intent]
	return r, ok, nil
}
func (m *runMemory) InsertRun(_ context.Context, r Run) error {
	m.runs[r.WorkspaceID+r.ConfirmationID] = r
	return nil
}
func (m *runMemory) InsertStartJob(_ context.Context, r Run) error {
	if m.jobError != nil {
		return m.jobError
	}
	m.jobs[r.ID] = r.JobID
	return nil
}
func (m *runMemory) AppendRunReady(_ context.Context, r Run) error {
	m.events[r.ID] = r.JobID
	return nil
}
func TestRunStartsOnceAndKeepsItsOriginalJob(t *testing.T) {
	m := &runMemory{runs: map[string]Run{}, jobs: map[string]string{}, events: map[string]string{}}
	in := RunInput{WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), VideoTaskID: kernel.NewID(), ConfirmationID: kernel.NewID(), UnitID: kernel.NewID(), WorkflowType: "marketing_video", Stage: "production", ProjectRevision: 1}
	in.RequestID = kernel.NewID()
	at := time.Date(2026, 11, 12, 0, 0, 0, 123456789, time.UTC)
	first, err := StartRunTx(context.Background(), m, in, at)
	if err != nil {
		t.Fatal(err)
	}
	if !first.CreatedAt.Equal(time.Date(2026, 11, 12, 0, 0, 0, 123456000, time.UTC)) {
		t.Fatal("new execution timestamp cannot roundtrip PostgreSQL precision")
	}
	again, err := StartRunTx(context.Background(), m, in, at.Add(time.Hour))
	if err != nil || again != first {
		t.Fatal("replay replaced execution identity", err)
	}
	if len(m.runs) != 1 || len(m.jobs) != 1 || len(m.events) != 1 || m.events[first.ID] != first.JobID {
		t.Fatal("missing or duplicate execution facts")
	}
	in.UnitID = kernel.NewID()
	if _, err := StartRunTx(context.Background(), m, in, at); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("intent changed billing unit: %v", err)
	}
}
func TestRunRejectsUnboundInputBeforeWrites(t *testing.T) {
	m := &runMemory{runs: map[string]Run{}}
	if _, err := StartRunTx(context.Background(), m, RunInput{}, time.Now()); !errors.Is(err, kernel.ErrInvalid) || len(m.runs) != 0 {
		t.Fatal("unbound execution accepted", err)
	}
}
