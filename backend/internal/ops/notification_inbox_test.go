package ops

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type inboxMemory struct {
	NotificationReadStore
	items []NotificationItem
	reads map[string]time.Time
	at    time.Time
}

func (m *inboxMemory) ListNotifications(context.Context, string, string, *NotificationPosition, int) ([]NotificationItem, time.Time, error) {
	return m.items, m.at, nil
}
func (m *inboxMemory) FindVisibleNotification(_ context.Context, wid, uid, id string) (NotificationItem, bool, error) {
	for _, r := range m.items {
		if r.Receipt.ID == id && r.Receipt.Source.WorkspaceID == wid && r.Receipt.Source.RecipientID == uid {
			at, exists := m.reads[id]
			if exists {
				r.ReadAt = &at
			}
			return r, true, nil
		}
	}
	return NotificationItem{}, false, nil
}
func (m *inboxMemory) MarkNotificationRead(_ context.Context, _, _, id string) (time.Time, error) {
	if at, ok := m.reads[id]; ok {
		return at, nil
	}
	m.reads[id] = m.at
	return m.at, nil
}
func inboxFixture(t *testing.T) (*Notifications, *inboxMemory, identity.Session, string) {
	t.Helper()
	source := notificationSource().Source
	at := source.OccurredAt.Add(time.Minute)
	receipt := NotificationReceipt{ID: kernel.NewID(), Source: source, Outcome: "delivered", RecordedAt: at}
	m := &inboxMemory{items: []NotificationItem{{Receipt: receipt}}, reads: map[string]time.Time{}, at: at.Add(time.Minute)}
	s, err := NewNotifications(func(ctx context.Context, session identity.Session, _ string, fn func(NotificationReadStore, string) error) error {
		return fn(m, session.UserID)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, m, identity.Session{UserID: source.RecipientID, IdentityDomain: identity.Merchant}, source.WorkspaceID
}
func TestNotificationReadIsIdempotentAndDoesNotRewriteDelivery(t *testing.T) {
	s, m, actor, wid := inboxFixture(t)
	ctx := context.Background()
	original := m.items[0].Receipt
	page, err := s.List(ctx, actor, wid, "", 20)
	if err != nil || len(page.Items) != 1 || page.Items[0].Receipt != original || page.ReadAt.IsZero() {
		t.Fatal(page, err)
	}
	first, err := s.MarkRead(ctx, actor, wid, original.ID)
	if err != nil || first.IsZero() {
		t.Fatal(first, err)
	}
	m.at = m.at.Add(time.Hour)
	second, err := s.MarkRead(ctx, actor, wid, original.ID)
	if err != nil || !first.Equal(second) || m.items[0].Receipt != original || len(m.reads) != 1 {
		t.Fatal("read acknowledgement rewrote original event", first, second, err)
	}
	other := actor
	other.UserID = kernel.NewID()
	if _, err := s.MarkRead(ctx, other, wid, original.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("another recipient marked original read", err)
	}
	if _, err := s.MarkRead(ctx, actor, kernel.NewID(), original.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("another workspace marked original read", err)
	}
}
func TestNotificationInboxDiscardsFailedAuthorizationAndRejectsForeignRows(t *testing.T) {
	_, m, actor, wid := inboxFixture(t)
	ctx := context.Background()
	s, err := NewNotifications(func(ctx context.Context, _ identity.Session, _ string, fn func(NotificationReadStore, string) error) error {
		if err := fn(m, actor.UserID); err != nil {
			return err
		}
		return kernel.ErrForbidden
	})
	if err != nil {
		t.Fatal(err)
	}
	if page, err := s.List(ctx, actor, wid, "", 20); !errors.Is(err, kernel.ErrForbidden) || len(page.Items) != 0 {
		t.Fatal("failed transaction returned inbox", page, err)
	}
	s, err = NewNotifications(func(ctx context.Context, _ identity.Session, _ string, fn func(NotificationReadStore, string) error) error {
		return fn(m, actor.UserID)
	})
	if err != nil {
		t.Fatal(err)
	}
	m.items[0].Receipt.Source.RecipientID = kernel.NewID()
	if page, err := s.List(ctx, actor, wid, "", 20); !errors.Is(err, kernel.ErrConflict) || len(page.Items) != 0 {
		t.Fatal("foreign row escaped owned query", page, err)
	}
}
