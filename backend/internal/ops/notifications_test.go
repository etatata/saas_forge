package ops

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type notificationMemory struct {
	NotificationEmissionStore
	receipt *NotificationReceipt
	writes  int
	at      time.Time
}

func (m *notificationMemory) NotificationNow(context.Context) (time.Time, error)          { return m.at, nil }
func (m *notificationMemory) LockNotification(context.Context, NotificationRequest) error { return nil }
func (m *notificationMemory) FindNotificationReceipt(context.Context, NotificationRequest) (NotificationReceipt, bool, error) {
	if m.receipt == nil {
		return NotificationReceipt{}, false, nil
	}
	return *m.receipt, true, nil
}
func (m *notificationMemory) AppendNotificationReceipt(_ context.Context, r NotificationReceipt) error {
	m.receipt = &r
	m.writes++
	return nil
}
func notificationSource() ResolvedNotification {
	return ResolvedNotification{Current: true, Source: NotificationSource{WorkspaceID: kernel.NewID(), RecipientID: kernel.NewID(), SourceKind: "task_outcome", EventID: kernel.NewID(), TaskID: kernel.NewID(), ProjectID: kernel.NewID(), ScopeID: kernel.NewID(), Revision: 3, Cycle: 1, Kind: "completed", OccurredAt: time.Date(2026, 11, 14, 3, 0, 0, 0, time.UTC)}}
}
func notificationRequest(s NotificationSource) NotificationRequest {
	return NotificationRequest{WorkspaceID: s.WorkspaceID, RecipientID: s.RecipientID, SourceKind: s.SourceKind, EventID: s.EventID}
}
func TestNotificationDeliveryRestoresOriginalEventAndNeverReactivatesStaleSource(t *testing.T) {
	ctx := context.Background()
	resolved := notificationSource()
	request := notificationRequest(resolved.Source)
	m := &notificationMemory{at: resolved.Source.OccurredAt.Add(time.Minute)}
	verify := func(context.Context, NotificationRequest) (ResolvedNotification, error) { return resolved, nil }
	first, err := DeliverNotificationTx(ctx, m, request, verify)
	if err != nil || first.Outcome != "delivered" || first.Source != resolved.Source || m.writes != 1 {
		t.Fatal(first, err)
	}
	resolved.Current = false
	replay, err := DeliverNotificationTx(ctx, m, request, verify)
	if err != nil || replay.ID != first.ID || replay.Outcome != "delivered" || m.writes != 1 {
		t.Fatal("late replay rewrote old delivery", replay, err)
	}
	m = &notificationMemory{at: m.at}
	stale, err := DeliverNotificationTx(ctx, m, request, verify)
	if err != nil || stale.Outcome != "stale" || m.writes != 1 {
		t.Fatal("old event generated new inbox item", stale, err)
	}
	resolved.Current = true
	if replay, err := DeliverNotificationTx(ctx, m, request, verify); err != nil || replay.ID != stale.ID || replay.Outcome != "stale" || m.writes != 1 {
		t.Fatal("old source reactivated", replay, err)
	}
}
func TestNotificationRequiresRegisteredSourceAndExactRecipientScope(t *testing.T) {
	ctx := context.Background()
	original := notificationSource()
	request := notificationRequest(original.Source)
	m := &notificationMemory{at: original.Source.OccurredAt}
	if _, err := DeliverNotificationTx(ctx, m, request, nil); !errors.Is(err, ErrUnavailable) || m.writes != 0 {
		t.Fatal("missing source accepted", err)
	}
	for _, change := range []func(*NotificationSource){func(s *NotificationSource) { s.RecipientID = kernel.NewID() }, func(s *NotificationSource) { s.WorkspaceID = kernel.NewID() }, func(s *NotificationSource) { s.EventID = kernel.NewID() }, func(s *NotificationSource) { s.Kind = "arbitrary-body" }, func(s *NotificationSource) { s.Revision = 0 }} {
		source := original
		change(&source.Source)
		if _, err := DeliverNotificationTx(ctx, m, request, func(context.Context, NotificationRequest) (ResolvedNotification, error) { return source, nil }); !errors.Is(err, kernel.ErrConflict) || m.writes != 0 {
			t.Fatal("unverified notification accepted", source, err)
		}
	}
}

func TestBillingSettlementNotificationReplaysImmutableFeeAnomalySource(t *testing.T) {
	resolved := ResolvedNotification{Current: true, Source: NotificationSource{
		WorkspaceID: kernel.NewID(), RecipientID: kernel.NewID(), SourceKind: BillingSettlementNotificationSource,
		EventID: kernel.NewID(), TaskID: kernel.NewID(), ProjectID: kernel.NewID(), Revision: 0, Cycle: 0,
		Kind: "fee_anomaly", OccurredAt: time.Date(2026, 11, 22, 3, 0, 0, 0, time.UTC),
	}}
	m := &notificationMemory{at: resolved.Source.OccurredAt}
	request := notificationRequest(resolved.Source)
	verify := func(context.Context, NotificationRequest) (ResolvedNotification, error) { return resolved, nil }
	first, err := DeliverNotificationTx(context.Background(), m, request, verify)
	if err != nil || first.Outcome != "delivered" || first.Source != resolved.Source || m.writes != 1 {
		t.Fatal(first, err)
	}
	replay, err := DeliverNotificationTx(context.Background(), m, request, verify)
	if err != nil || replay != first || m.writes != 1 {
		t.Fatal("billing settlement notification was not deduplicated", replay, err)
	}
}
