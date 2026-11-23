package ops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type NotificationItem struct {
	Receipt NotificationReceipt `json:"receipt"`
	ReadAt  *time.Time          `json:"readAt"`
}
type NotificationPosition struct {
	RecordedAt time.Time
	ID         string
}
type NotificationPage struct {
	Items      []NotificationItem `json:"items"`
	ReadAt     time.Time          `json:"readAt"`
	NextCursor *string            `json:"nextCursor"`
}
type NotificationReadStore interface {
	ListNotifications(context.Context, string, string, *NotificationPosition, int) ([]NotificationItem, time.Time, error)
	FindVisibleNotification(context.Context, string, string, string) (NotificationItem, bool, error)
	MarkNotificationRead(context.Context, string, string, string) (time.Time, error)
}
type NotificationTransactions func(context.Context, identity.Session, string, func(NotificationReadStore, string) error) error
type Notifications struct{ within NotificationTransactions }

func NewNotifications(within NotificationTransactions) (*Notifications, error) {
	if within == nil {
		return nil, ErrUnavailable
	}
	return &Notifications{within: within}, nil
}

type notificationCursor struct {
	WorkspaceID, RecipientID, ID string
	RecordedAt                   time.Time
}

func validInboxItem(item NotificationItem, wid, uid string) bool {
	r := item.Receipt
	return validNotificationSource(r.Source) && r.Source.WorkspaceID == wid && r.Source.RecipientID == uid && r.Outcome == "delivered" && creditID.MatchString(r.ID) && !r.RecordedAt.IsZero() && (item.ReadAt == nil || !item.ReadAt.IsZero())
}
func (s *Notifications) List(ctx context.Context, session identity.Session, wid, cursor string, limit int) (NotificationPage, error) {
	empty := NotificationPage{Items: []NotificationItem{}}
	if s == nil || s.within == nil {
		return empty, ErrUnavailable
	}
	out := empty
	err := s.within(ctx, session, wid, func(store NotificationReadStore, uid string) error {
		if session.IdentityDomain != identity.Merchant || uid != session.UserID || !creditID.MatchString(uid) {
			return kernel.ErrForbidden
		}
		if store == nil {
			return ErrUnavailable
		}
		if !creditID.MatchString(wid) || limit < 1 || limit > 100 || len(cursor) > 1024 {
			return kernel.ErrInvalid
		}
		var after *NotificationPosition
		if cursor != "" {
			var c notificationCursor
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			if err != nil || json.Unmarshal(raw, &c) != nil || c.WorkspaceID != wid || c.RecipientID != uid || !creditID.MatchString(c.ID) || c.RecordedAt.IsZero() {
				return kernel.ErrInvalid
			}
			after = &NotificationPosition{RecordedAt: c.RecordedAt.UTC(), ID: c.ID}
		}
		items, at, err := store.ListNotifications(ctx, wid, uid, after, limit+1)
		if err != nil {
			return err
		}
		if at.IsZero() {
			return ErrUnavailable
		}
		if len(items) > limit+1 {
			return kernel.ErrConflict
		}
		for i, item := range items {
			if !validInboxItem(item, wid, uid) {
				return kernel.ErrConflict
			}
			if item.ReadAt != nil {
				v := item.ReadAt.UTC()
				items[i].ReadAt = &v
			}
		}
		if len(items) > limit {
			items = items[:limit]
			tail := items[limit-1].Receipt
			raw, err := json.Marshal(notificationCursor{WorkspaceID: wid, RecipientID: uid, ID: tail.ID, RecordedAt: tail.RecordedAt.UTC()})
			if err != nil {
				return err
			}
			next := base64.RawURLEncoding.EncodeToString(raw)
			out.NextCursor = &next
		}
		if items != nil {
			out.Items = items
		}
		out.ReadAt = at.UTC().Truncate(time.Microsecond)
		return nil
	})
	if err != nil {
		return empty, err
	}
	return out, nil
}
func (s *Notifications) MarkRead(ctx context.Context, session identity.Session, wid, id string) (time.Time, error) {
	if s == nil || s.within == nil {
		return time.Time{}, ErrUnavailable
	}
	var out time.Time
	err := s.within(ctx, session, wid, func(store NotificationReadStore, uid string) error {
		if session.IdentityDomain != identity.Merchant || uid != session.UserID || !creditID.MatchString(uid) {
			return kernel.ErrForbidden
		}
		if store == nil {
			return ErrUnavailable
		}
		if !validNotificationIDs(wid, id) {
			return kernel.ErrInvalid
		}
		item, found, err := store.FindVisibleNotification(ctx, wid, uid, id)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		if !validInboxItem(item, wid, uid) || item.Receipt.ID != id {
			return kernel.ErrConflict
		}
		if item.ReadAt != nil {
			out = item.ReadAt.UTC()
			return nil
		}
		out, err = store.MarkNotificationRead(ctx, wid, uid, id)
		if err != nil {
			return err
		}
		if out.IsZero() {
			return kernel.ErrConflict
		}
		out = out.UTC().Truncate(time.Microsecond)
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return out, nil
}
