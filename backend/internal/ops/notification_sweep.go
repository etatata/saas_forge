package ops

import (
	"context"
	"math"
	"time"

	"dianying.local/backend/internal/kernel"
)

type NotificationEventPosition struct {
	OccurredAt time.Time
	EventID    string
}
type NotificationCandidate struct {
	WorkspaceID, EventID string
	Position             NotificationEventPosition
}
type NotificationSweep struct {
	Revision     int64
	After, Upper *NotificationEventPosition
}
type NotificationSweepResult struct{ Processed bool }
type NotificationSweepStore interface {
	LockNotificationSweep(context.Context) (NotificationSweep, error)
	SaveNotificationSweep(context.Context, int64, NotificationSweep) error
}
type NotificationQueueSource interface {
	NotificationHighWater(context.Context) (*NotificationEventPosition, error)
	NextNotification(context.Context, *NotificationEventPosition, NotificationEventPosition) (NotificationCandidate, bool, error)
}

func notificationPositionBefore(a, b NotificationEventPosition) bool {
	return a.OccurredAt.Before(b.OccurredAt) || (a.OccurredAt.Equal(b.OccurredAt) && a.EventID < b.EventID)
}
func copyNotificationPosition(p *NotificationEventPosition) (*NotificationEventPosition, bool) {
	if p == nil {
		return nil, true
	}
	out := *p
	if out.OccurredAt.IsZero() || !creditID.MatchString(out.EventID) {
		return nil, false
	}
	out.OccurredAt = out.OccurredAt.UTC().Truncate(time.Microsecond)
	return &out, true
}

// SweepTaskNotificationsTx consumes at most one owner event. The caller binds
// checkpoint, delivery and source readers to this same transaction. A bounded
// pass always wraps, so late commits behind a cursor remain discoverable.
func SweepTaskNotificationsTx(ctx context.Context, store NotificationSweepStore, source NotificationQueueSource, deliver func(context.Context, NotificationCandidate) (NotificationReceipt, error)) (NotificationSweepResult, error) {
	empty := NotificationSweepResult{}
	if store == nil || source == nil || deliver == nil {
		return empty, ErrUnavailable
	}
	state, err := store.LockNotificationSweep(ctx)
	if err != nil {
		return empty, err
	}
	if state.Revision < 0 || state.Revision == math.MaxInt64 {
		return empty, kernel.ErrConflict
	}
	after, ok := copyNotificationPosition(state.After)
	if !ok {
		return empty, kernel.ErrConflict
	}
	upper, ok := copyNotificationPosition(state.Upper)
	if !ok || (after != nil && upper == nil) || (after != nil && notificationPositionBefore(*upper, *after)) {
		return empty, kernel.ErrConflict
	}
	if upper == nil {
		high, err := source.NotificationHighWater(ctx)
		if err != nil {
			return empty, err
		}
		upper, ok = copyNotificationPosition(high)
		if !ok {
			return empty, kernel.ErrConflict
		}
		if upper == nil {
			return empty, nil
		}
	}
	next := NotificationSweep{Revision: state.Revision + 1, After: after, Upper: upper}
	candidate, found, err := source.NextNotification(ctx, after, *upper)
	if err != nil {
		return empty, err
	}
	if !found {
		next.After, next.Upper = nil, nil
		if err := store.SaveNotificationSweep(ctx, state.Revision, next); err != nil {
			return empty, err
		}
		return empty, nil
	}
	position, ok := copyNotificationPosition(&candidate.Position)
	if !ok || !validNotificationIDs(candidate.WorkspaceID, candidate.EventID) || candidate.EventID != position.EventID || notificationPositionBefore(*upper, *position) || (after != nil && !notificationPositionBefore(*after, *position)) {
		return empty, kernel.ErrConflict
	}
	candidate.Position = *position
	receipt, err := deliver(ctx, candidate)
	if err != nil {
		return empty, err
	}
	if !validNotificationSource(receipt.Source) || !creditID.MatchString(receipt.ID) || receipt.RecordedAt.IsZero() || (receipt.Outcome != "delivered" && receipt.Outcome != "stale") || receipt.Source.WorkspaceID != candidate.WorkspaceID || receipt.Source.EventID != candidate.EventID || !receipt.Source.OccurredAt.Equal(position.OccurredAt) {
		return empty, kernel.ErrConflict
	}
	next.After = position
	if err := store.SaveNotificationSweep(ctx, state.Revision, next); err != nil {
		return empty, err
	}
	return NotificationSweepResult{Processed: true}, nil
}
