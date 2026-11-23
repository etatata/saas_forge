package ops

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type notificationSweepMemory struct {
	state        NotificationSweep
	events       []NotificationCandidate
	receipts     map[string]NotificationReceipt
	failDelivery bool
}

func (m *notificationSweepMemory) LockNotificationSweep(context.Context) (NotificationSweep, error) {
	return m.state, nil
}
func (m *notificationSweepMemory) SaveNotificationSweep(_ context.Context, expected int64, next NotificationSweep) error {
	if m.state.Revision != expected {
		return kernel.ErrConflict
	}
	m.state = next
	return nil
}
func sweepBefore(a, b NotificationEventPosition) bool {
	return a.OccurredAt.Before(b.OccurredAt) || (a.OccurredAt.Equal(b.OccurredAt) && a.EventID < b.EventID)
}
func (m *notificationSweepMemory) NotificationHighWater(context.Context) (*NotificationEventPosition, error) {
	if len(m.events) == 0 {
		return nil, nil
	}
	events := append([]NotificationCandidate{}, m.events...)
	sort.Slice(events, func(i, j int) bool { return sweepBefore(events[i].Position, events[j].Position) })
	p := events[len(events)-1].Position
	return &p, nil
}
func (m *notificationSweepMemory) NextNotification(_ context.Context, after *NotificationEventPosition, upper NotificationEventPosition) (NotificationCandidate, bool, error) {
	events := append([]NotificationCandidate{}, m.events...)
	sort.Slice(events, func(i, j int) bool { return sweepBefore(events[i].Position, events[j].Position) })
	for _, e := range events {
		if (after == nil || sweepBefore(*after, e.Position)) && !sweepBefore(upper, e.Position) {
			return e, true, nil
		}
	}
	return NotificationCandidate{}, false, nil
}
func (m *notificationSweepMemory) deliver(_ context.Context, c NotificationCandidate) (NotificationReceipt, error) {
	if m.failDelivery {
		return NotificationReceipt{}, errors.New("synthetic receipt failure")
	}
	if r, found := m.receipts[c.EventID]; found {
		return r, nil
	}
	source := notificationSource().Source
	source.WorkspaceID, source.EventID, source.OccurredAt = c.WorkspaceID, c.EventID, c.Position.OccurredAt
	r := NotificationReceipt{ID: kernel.NewID(), Source: source, Outcome: "delivered", RecordedAt: c.Position.OccurredAt.Add(time.Second)}
	m.receipts[c.EventID] = r
	return r, nil
}
func sweepCandidate(wid, id string, at time.Time) NotificationCandidate {
	return NotificationCandidate{WorkspaceID: wid, EventID: id, Position: NotificationEventPosition{EventID: id, OccurredAt: at}}
}

func TestNotificationSweepFreezesUpperBoundAndRevisitsLateCommittedEvents(t *testing.T) {
	ctx := context.Background()
	wid := kernel.NewID()
	at := time.Date(2026, 11, 14, 5, 0, 0, 0, time.UTC)
	one := sweepCandidate(wid, "00000000-0000-0000-0000-000000000001", at)
	late := sweepCandidate(wid, "00000000-0000-0000-0000-000000000002", at.Add(time.Second))
	three := sweepCandidate(wid, "00000000-0000-0000-0000-000000000003", at.Add(2*time.Second))
	future := sweepCandidate(wid, "00000000-0000-0000-0000-000000000004", at.Add(3*time.Second))
	m := &notificationSweepMemory{events: []NotificationCandidate{one, three}, receipts: map[string]NotificationReceipt{}}
	step := func() NotificationSweepResult {
		t.Helper()
		out, err := SweepTaskNotificationsTx(ctx, m, m, m.deliver)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := step(); !out.Processed || m.state.After == nil || m.state.After.EventID != one.EventID || m.state.Upper == nil || m.state.Upper.EventID != three.EventID {
		t.Fatal("first page did not freeze committed upper bound", out, m.state)
	}
	m.events = append(m.events, future)
	if out := step(); !out.Processed || m.state.After.EventID != three.EventID {
		t.Fatal("source order advanced incorrectly", out, m.state)
	}
	m.events = append(m.events, late) // committed after the cursor already passed it
	if out := step(); out.Processed || m.state.After != nil || m.state.Upper != nil {
		t.Fatal("pass never ended or exceeded frozen bound", out, m.state)
	}
	if _, found := m.receipts[future.EventID]; found {
		t.Fatal("newer event enlarged an in-flight pass")
	}
	original := m.receipts[one.EventID]
	for i := 0; i < 4; i++ {
		if out := step(); !out.Processed {
			t.Fatal("new pass missed committed source", i)
		}
	}
	if out := step(); out.Processed || m.state.After != nil || m.state.Upper != nil {
		t.Fatal("second bounded pass did not finish", out, m.state)
	}
	if len(m.receipts) != 4 || m.receipts[one.EventID] != original || m.receipts[late.EventID].ID == "" {
		t.Fatal("late commit lost or old receipt rewritten", m.receipts)
	}
}

func TestNotificationSweepDoesNotAdvanceAfterDeliveryFailure(t *testing.T) {
	at := time.Date(2026, 11, 14, 5, 0, 0, 0, time.UTC)
	candidate := sweepCandidate(kernel.NewID(), kernel.NewID(), at)
	m := &notificationSweepMemory{state: NotificationSweep{Revision: 4}, events: []NotificationCandidate{candidate}, receipts: map[string]NotificationReceipt{}, failDelivery: true}
	out, err := SweepTaskNotificationsTx(context.Background(), m, m, m.deliver)
	if err == nil || out.Processed || m.state.Revision != 4 || m.state.After != nil || m.state.Upper != nil {
		t.Fatal("failed receipt advanced checkpoint", out, m.state, err)
	}
	m.failDelivery = false
	out, err = SweepTaskNotificationsTx(context.Background(), m, m, m.deliver)
	if err != nil || !out.Processed || m.state.Revision != 5 || len(m.receipts) != 1 {
		t.Fatal("original source could not recover", out, m.state, err)
	}
}

func TestNotificationSweepRejectsInvalidCheckpointAndForeignCandidate(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 14, 5, 0, 0, 0, time.UTC)
	p := NotificationEventPosition{EventID: kernel.NewID(), OccurredAt: at}
	m := &notificationSweepMemory{state: NotificationSweep{Revision: 1, After: &p}, receipts: map[string]NotificationReceipt{}}
	if _, err := SweepTaskNotificationsTx(ctx, m, m, m.deliver); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("cursor without frozen upper accepted", err)
	}
	m.state = NotificationSweep{}
	m.events = []NotificationCandidate{{WorkspaceID: kernel.NewID(), EventID: kernel.NewID(), Position: p}}
	if _, err := SweepTaskNotificationsTx(ctx, m, m, m.deliver); !errors.Is(err, kernel.ErrConflict) || m.state.Revision != 0 || len(m.receipts) != 0 {
		t.Fatal("candidate event identity drifted", err, m.state)
	}
}
