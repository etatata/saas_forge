package ops

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"time"
)

// NotificationSource is immutable, body-free provenance. Current task state is
// never copied into an ops status projection or used here as execution authority.
type NotificationSource struct {
	WorkspaceID string    `json:"workspaceId"`
	RecipientID string    `json:"recipientId"`
	SourceKind  string    `json:"sourceKind"`
	EventID     string    `json:"eventId"`
	TaskID      string    `json:"taskId"`
	ProjectID   string    `json:"projectId"`
	ScopeID     string    `json:"scopeId"`
	Revision    int64     `json:"revision"`
	Cycle       int64     `json:"cycle"`
	Kind        string    `json:"kind"`
	OccurredAt  time.Time `json:"occurredAt"`
}
type ResolvedNotification struct {
	Source  NotificationSource
	Current bool
}
type NotificationRequest struct{ WorkspaceID, RecipientID, SourceKind, EventID string }

const WaitReminderNotificationSource = "task_wait_reminder"
const BillingSettlementNotificationSource = "billing_settlement"

type NotificationReceipt struct {
	ID         string             `json:"id"`
	Source     NotificationSource `json:"source"`
	Outcome    string             `json:"outcome"`
	RecordedAt time.Time          `json:"recordedAt"`
}
type NotificationEmissionStore interface {
	NotificationNow(context.Context) (time.Time, error)
	LockNotification(context.Context, NotificationRequest) error
	FindNotificationReceipt(context.Context, NotificationRequest) (NotificationReceipt, bool, error)
	AppendNotificationReceipt(context.Context, NotificationReceipt) error
}

func validNotificationIDs(ids ...string) bool {
	for _, id := range ids {
		if !creditID.MatchString(id) {
			return false
		}
	}
	return true
}
func validNotificationSource(s NotificationSource) bool {
	if !validNotificationIDs(s.WorkspaceID, s.RecipientID, s.EventID, s.TaskID, s.ProjectID) || s.Revision < 0 || s.Cycle < 0 || s.OccurredAt.IsZero() {
		return false
	}
	if s.SourceKind == BillingSettlementNotificationSource {
		return s.Kind == "fee_anomaly" && s.Revision == 0 && s.Cycle == 0 && s.ScopeID == ""
	}
	if s.SourceKind == WaitReminderNotificationSource {
		return s.Kind == "wait_reminder" && (validNotificationIDs(s.ScopeID) || s.ScopeID == "" && s.Cycle == 0)
	}
	return s.SourceKind == "task_outcome" && s.Revision > 0 && validNotificationIDs(s.ScopeID) && (s.Kind == "completed" || s.Kind == "needs_input" || s.Kind == "failed" || s.Kind == "delayed" || s.Kind == "cancel_requested" || s.Kind == "closed")
}

// DeliverNotificationTx joins the notification consumer's short transaction.
// A registered resolver must hold the real owner task stable across dedup waits;
// a job publication callback must never call this while holding its job lock.
func DeliverNotificationTx(ctx context.Context, store NotificationEmissionStore, in NotificationRequest, resolve func(context.Context, NotificationRequest) (ResolvedNotification, error)) (NotificationReceipt, error) {
	if !validNotificationIDs(in.WorkspaceID, in.RecipientID, in.EventID) || (in.SourceKind != "task_outcome" && in.SourceKind != WaitReminderNotificationSource && in.SourceKind != BillingSettlementNotificationSource) {
		return NotificationReceipt{}, kernel.ErrInvalid
	}
	if store == nil || resolve == nil {
		return NotificationReceipt{}, ErrUnavailable
	}
	if err := store.LockNotification(ctx, in); err != nil {
		return NotificationReceipt{}, err
	}
	resolved, err := resolve(ctx, in)
	if err != nil {
		return NotificationReceipt{}, err
	}
	source := resolved.Source
	source.OccurredAt = source.OccurredAt.UTC().Truncate(time.Microsecond)
	if !validNotificationSource(source) || source.WorkspaceID != in.WorkspaceID || source.RecipientID != in.RecipientID || source.EventID != in.EventID || source.SourceKind != in.SourceKind {
		return NotificationReceipt{}, kernel.ErrConflict
	}
	old, found, err := store.FindNotificationReceipt(ctx, in)
	if err != nil {
		return NotificationReceipt{}, err
	}
	if found {
		if old.Source != source || !creditID.MatchString(old.ID) || (old.Outcome != "delivered" && old.Outcome != "stale") || old.RecordedAt.IsZero() {
			return NotificationReceipt{}, kernel.ErrConflict
		}
		return old, nil
	}
	at, err := store.NotificationNow(ctx)
	if err != nil {
		return NotificationReceipt{}, err
	}
	if at.IsZero() {
		return NotificationReceipt{}, kernel.ErrInvalid
	}
	outcome := "delivered"
	if !resolved.Current {
		outcome = "stale"
	}
	receipt := NotificationReceipt{ID: kernel.NewID(), Source: source, Outcome: outcome, RecordedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.AppendNotificationReceipt(ctx, receipt); err != nil {
		return NotificationReceipt{}, err
	}
	return receipt, nil
}
