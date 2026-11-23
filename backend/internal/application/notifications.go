package application

import (
	"context"
	"database/sql"
	"sync"
	"time"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
)

type NotificationTransactions interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}

var ErrNotificationUnavailable = ops.ErrUnavailable

type MerchantNotifications struct {
	inbox *ops.Notifications
}

func NewMerchantNotifications(inbox *ops.Notifications) *MerchantNotifications {
	return &MerchantNotifications{inbox: inbox}
}

type MerchantNotification struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	ProjectID  string     `json:"projectId"`
	TaskID     string     `json:"taskId"`
	OccurredAt time.Time  `json:"occurredAt"`
	ReadAt     *time.Time `json:"readAt"`
}

type MerchantNotificationPage struct {
	Items      []MerchantNotification `json:"items"`
	ReadAt     time.Time              `json:"readAt"`
	NextCursor *string                `json:"nextCursor"`
}

func (s *MerchantNotifications) List(ctx context.Context, session identity.Session, wid, cursor string, limit int) (MerchantNotificationPage, error) {
	if s == nil {
		return MerchantNotificationPage{}, ErrNotificationUnavailable
	}
	page, err := s.inbox.List(ctx, session, wid, cursor, limit)
	if err != nil {
		return MerchantNotificationPage{}, err
	}
	items := make([]MerchantNotification, 0, len(page.Items))
	for _, item := range page.Items {
		source := item.Receipt.Source
		items = append(items, MerchantNotification{
			ID: item.Receipt.ID, Kind: source.Kind, ProjectID: source.ProjectID,
			TaskID: source.TaskID, OccurredAt: source.OccurredAt, ReadAt: item.ReadAt,
		})
	}
	return MerchantNotificationPage{Items: items, ReadAt: page.ReadAt, NextCursor: page.NextCursor}, nil
}

func (s *MerchantNotifications) MarkRead(ctx context.Context, session identity.Session, wid, id string) (time.Time, error) {
	if s == nil {
		return time.Time{}, ErrNotificationUnavailable
	}
	return s.inbox.MarkRead(ctx, session, wid, id)
}

func remindTaskWaitTx(ctx context.Context, tx *sql.Tx, waits creation.TaskWaitReminderStore, wid, id string) error {
	posted, err := creation.RecordTaskWaitReminderTx(ctx, waits, wid, id)
	if err != nil || !posted {
		return err
	}
	source, err := creationstore.New(tx, creationstore.References{}).TaskWaitReminderSource(ctx, wid, id)
	if err != nil {
		return err
	}
	in := ops.NotificationRequest{WorkspaceID: wid, RecipientID: source.RecipientID, SourceKind: ops.WaitReminderNotificationSource, EventID: id}
	_, err = ops.DeliverNotificationTx(ctx, opsstore.New(tx), in, func(context.Context, ops.NotificationRequest) (ops.ResolvedNotification, error) {
		return ops.ResolvedNotification{Current: source.Current, Source: ops.NotificationSource{
			WorkspaceID: source.WorkspaceID, RecipientID: source.RecipientID, SourceKind: ops.WaitReminderNotificationSource, EventID: source.EventID,
			TaskID: source.TaskID, ProjectID: source.ProjectID, ScopeID: source.ScopeID, Revision: source.Revision, Cycle: source.Cycle,
			Kind: "wait_reminder", OccurredAt: source.OccurredAt,
		}}, nil
	})
	return err
}

type TaskNotifications struct {
	txs     NotificationTransactions
	release *taskWaitReleaseSweep
}

type taskWaitReleaseSweep struct {
	mu         sync.Mutex
	retryAfter time.Duration
	after      billingstore.TaskWaitReleasePosition
}

func NewTaskNotifications(txs NotificationTransactions) *TaskNotifications {
	return &TaskNotifications{txs: txs}
}

func (s *TaskNotifications) WithTaskWaitReleaseSweep(retryAfter time.Duration) *TaskNotifications {
	configured := *s
	configured.release = &taskWaitReleaseSweep{retryAfter: retryAfter}
	return &configured
}

// Deliver consumes a committed owner event in its own short transaction, never
// from a job publication callback. Recipient identity cannot come from a browser.
func (s *TaskNotifications) Deliver(ctx context.Context, wid, event string) (ops.NotificationReceipt, error) {
	var out ops.NotificationReceipt
	if s == nil || s.txs == nil {
		return out, ops.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, event) {
		return out, kernel.ErrInvalid
	}
	err := s.txs.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = deliverTaskNotificationTx(ctx, tx, wid, event)
		return err
	})
	if err != nil {
		return ops.NotificationReceipt{}, err
	}
	return out, nil
}

func (s *TaskNotifications) DeliverBillingSettlement(ctx context.Context, wid, event string) (ops.NotificationReceipt, error) {
	var out ops.NotificationReceipt
	if s == nil || s.txs == nil {
		return out, ops.ErrUnavailable
	}
	err := s.txs.WithinTx(ctx, func(ctxTx *sql.Tx) error {
		resolved, err := opsstore.New(ctxTx).LockBillingSettlementNotificationSource(ctx, wid, event)
		if err != nil {
			return err
		}
		in := ops.NotificationRequest{WorkspaceID: wid, RecipientID: resolved.Source.RecipientID, SourceKind: ops.BillingSettlementNotificationSource, EventID: event}
		out, err = ops.DeliverNotificationTx(ctx, opsstore.New(ctxTx), in, func(context.Context, ops.NotificationRequest) (ops.ResolvedNotification, error) {
			return resolved, nil
		})
		return err
	})
	if err != nil {
		return ops.NotificationReceipt{}, err
	}
	return out, nil
}

func deliverTaskNotificationTx(ctx context.Context, tx *sql.Tx, wid, event string) (ops.NotificationReceipt, error) {
	source, err := creationreadmodel.TaskNotificationQueries(tx).LockTaskNotificationSource(ctx, wid, event)
	if err != nil {
		return ops.NotificationReceipt{}, err
	}
	kind := ""
	switch source.Status {
	case "succeeded":
		kind = "completed"
	case "awaiting_input", "awaiting_confirmation":
		kind = "needs_input"
	case "failed":
		kind = "failed"
	default:
		if source.ControlKind == "" {
			return ops.NotificationReceipt{}, kernel.ErrConflict
		}
	}
	switch source.ControlKind {
	case "business_timeout":
		kind = "delayed"
	case "cancel_requested":
		kind = "cancel_requested"
	case "":
	default:
		kind = "closed"
	}
	r := ops.ResolvedNotification{Source: ops.NotificationSource{WorkspaceID: source.WorkspaceID, RecipientID: source.RecipientID, SourceKind: "task_outcome", EventID: source.EventID, TaskID: source.TaskID, ProjectID: source.ProjectID, ScopeID: source.ScopeID, Revision: source.Revision, Cycle: source.Cycle, Kind: kind, OccurredAt: source.OccurredAt}, Current: source.Current}
	// The source task's shared lock is held across the later deduplication wait.
	in := ops.NotificationRequest{WorkspaceID: wid, RecipientID: source.RecipientID, SourceKind: "task_outcome", EventID: event}
	return ops.DeliverNotificationTx(ctx, opsstore.New(tx), in, func(context.Context, ops.NotificationRequest) (ops.ResolvedNotification, error) { return r, nil })
}

// ProcessNext gives committed waits an independent expiry turn before funds and notifications.
func (s *TaskNotifications) ProcessNext(ctx context.Context) (bool, error) {
	if s == nil || s.txs == nil {
		return false, ops.ErrUnavailable
	}
	var expired bool
	if err := s.txs.WithinTx(ctx, func(tx *sql.Tx) error {
		waits := creationstore.New(tx, creationstore.References{})
		wid, id, found, err := waits.FindDueTaskWait(ctx)
		if err != nil || !found {
			return err
		}
		expired = true
		return creation.ExpireTaskWaitTx(ctx, waits, wid, id)
	}); err != nil {
		return false, err
	}
	var released bool
	if s.release != nil && s.release.retryAfter > 0 {
		var err error
		released, err = s.release.processNext(ctx, s.txs)
		if err != nil {
			return false, err
		}
	}
	var notified bool
	if err := s.txs.WithinTx(ctx, func(tx *sql.Tx) error {
		out, err := ops.SweepTaskNotificationsTx(ctx, opsstore.New(tx), taskNotificationQueue{creationreadmodel.TaskNotificationQueries(tx)}, func(ctx context.Context, c ops.NotificationCandidate) (ops.NotificationReceipt, error) {
			return deliverTaskNotificationTx(ctx, tx, c.WorkspaceID, c.EventID)
		})
		notified = out.Processed
		return err
	}); err != nil {
		return false, err
	}
	// The ordinary scan may continually have work. Give reminders their own
	// turn and avoid holding the scan checkpoint while locking another task.
	var reminded bool
	if err := s.txs.WithinTx(ctx, func(tx *sql.Tx) error {
		waits := creationstore.New(tx, creationstore.References{})
		wid, id, found, err := waits.FindDueTaskWaitReminder(ctx)
		if err != nil || !found {
			return err
		}
		reminded = true
		return remindTaskWaitTx(ctx, tx, waits, wid, id)
	}); err != nil {
		return false, err
	}
	return expired || released || notified || reminded, nil
}

func (s *taskWaitReleaseSweep) processNext(ctx context.Context, txs NotificationTransactions) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	after := s.after
	var processed bool
	err := txs.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		processed, err = sweepTaskWaitReleaseTx(ctx, tx, s.retryAfter, &after)
		return err
	})
	if err == nil {
		s.after = after
	}
	return processed, err
}

type taskNotificationQueue struct {
	reader creation.TaskNotificationQueries
}

func (q taskNotificationQueue) NotificationHighWater(ctx context.Context) (*ops.NotificationEventPosition, error) {
	high, err := q.reader.NotificationHighWater(ctx)
	if err != nil || high == nil {
		return nil, err
	}
	return &ops.NotificationEventPosition{OccurredAt: high.OccurredAt, EventID: high.EventID}, nil
}
func (q taskNotificationQueue) NextNotification(ctx context.Context, after *ops.NotificationEventPosition, upper ops.NotificationEventPosition) (ops.NotificationCandidate, bool, error) {
	var sourceAfter *creation.TaskNotificationPosition
	if after != nil {
		sourceAfter = &creation.TaskNotificationPosition{OccurredAt: after.OccurredAt, EventID: after.EventID}
	}
	candidate, found, err := q.reader.NextNotification(ctx, sourceAfter, creation.TaskNotificationPosition{OccurredAt: upper.OccurredAt, EventID: upper.EventID})
	return ops.NotificationCandidate{WorkspaceID: candidate.WorkspaceID, EventID: candidate.EventID, Position: ops.NotificationEventPosition{OccurredAt: candidate.OccurredAt, EventID: candidate.EventID}}, found, err
}
