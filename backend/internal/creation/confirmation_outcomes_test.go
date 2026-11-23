package creation

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type outcomeMemory struct {
	status   string
	queued   *QueuedConfirmation
	rejected []RejectedConfirmation
	failure  error
}

func (m *outcomeMemory) LockOutcomeTask(context.Context, string, string) (TaskIdentity, error) {
	return TaskIdentity{ProjectRef: "00000000-0000-4000-8000-000000000001", Status: m.status}, nil
}
func (m *outcomeMemory) FindQueuedConfirmation(context.Context, string, string) (QueuedConfirmation, bool, error) {
	if m.queued == nil {
		return QueuedConfirmation{}, false, nil
	}
	return *m.queued, true, nil
}
func (m *outcomeMemory) QueueTask(context.Context, string, string, time.Time) error {
	m.status = "queued"
	return nil
}
func (m *outcomeMemory) InsertQueuedConfirmation(_ context.Context, _, _ string, q QueuedConfirmation, _ time.Time) error {
	if m.failure != nil {
		return m.failure
	}
	m.queued = &q
	return nil
}
func (m *outcomeMemory) InsertRejectedConfirmation(_ context.Context, _, _ string, r RejectedConfirmation, _ time.Time) error {
	if m.failure != nil {
		return m.failure
	}
	m.rejected = append(m.rejected, r)
	return nil
}
func TestQueuedConfirmationKeepsOneExecutionAndRunningState(t *testing.T) {
	m := &outcomeMemory{status: "awaiting_confirmation"}
	s := New(nil, nil)
	ctx := context.Background()
	q := QueuedConfirmation{ProjectID: "00000000-0000-4000-8000-000000000001", TaskID: kernel.NewID(), ConfirmationID: kernel.NewID(), UnitID: kernel.NewID(), RunID: kernel.NewID(), ActorID: kernel.NewID()}
	if err := s.RecordQueuedConfirmationTx(ctx, m, kernel.NewID(), q); err != nil || m.status != "queued" {
		t.Fatal("task not queued", err)
	}
	m.status = "running"
	if err := s.RecordQueuedConfirmationTx(ctx, m, kernel.NewID(), q); err != nil || m.status != "running" {
		t.Fatal("replay regressed running task", err)
	}
	q.RunID = kernel.NewID()
	if err := s.RecordQueuedConfirmationTx(ctx, m, kernel.NewID(), q); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("queued confirmation changed run", err)
	}
}
func TestRejectedConfirmationPreservesTaskStateAndPropagatesStorageFailure(t *testing.T) {
	m := &outcomeMemory{status: "awaiting_confirmation"}
	s := New(nil, nil)
	r := RejectedConfirmation{ProjectID: "00000000-0000-4000-8000-000000000001", TaskID: kernel.NewID(), ConfirmationID: kernel.NewID(), UnitID: kernel.NewID(), ActorID: kernel.NewID(), ActionDigest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ReasonCode: "INSUFFICIENT_CREDITS"}
	r.OccurredAt = time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	if err := s.RecordRejectedConfirmationTx(context.Background(), m, kernel.NewID(), r); err != nil || m.status != "awaiting_confirmation" || len(m.rejected) != 1 {
		t.Fatal("rejection changed execution status", err)
	}
	m.failure = errors.New("events unavailable")
	if err := s.RecordRejectedConfirmationTx(context.Background(), m, kernel.NewID(), r); !errors.Is(err, m.failure) {
		t.Fatal("rejection evidence failure hidden", err)
	}
}
