package opsstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
)

type NotificationWorkspaceTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
	RevalidateWorkspaceTx(context.Context, *sql.Tx, identity.Session, string) error
}

func NewNotifications(auth NotificationWorkspaceTransactions) (*ops.Notifications, error) {
	if auth == nil {
		return nil, ops.ErrUnavailable
	}
	return ops.NewNotifications(func(ctx context.Context, session identity.Session, wid string, fn func(ops.NotificationReadStore, string) error) error {
		return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
			if err := fn(New(tx), session.UserID); err != nil {
				return err
			}
			return auth.RevalidateWorkspaceTx(ctx, tx, session, wid)
		})
	})
}
func (s *Store) NotificationNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), err
}

func (s *Store) LockBillingSettlementNotificationSource(ctx context.Context, wid, event string) (ops.ResolvedNotification, error) {
	var source ops.NotificationSource
	var current bool
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id,event_id,video_task_id,project_id,recipient_id,occurred_at,is_current FROM billing_lock_notification_source($1,$2)`, wid, event).Scan(&source.WorkspaceID, &source.EventID, &source.TaskID, &source.ProjectID, &source.RecipientID, &source.OccurredAt, &current)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ops.ResolvedNotification{}, kernel.ErrNotFound
		}
		return ops.ResolvedNotification{}, err
	}
	source.SourceKind = ops.BillingSettlementNotificationSource
	source.Kind = "fee_anomaly"
	return ops.ResolvedNotification{Current: current, Source: source}, nil
}
func (s *Store) LockNotification(ctx context.Context, in ops.NotificationRequest) error {
	key, _ := json.Marshal([]string{"ops-notification", in.RecipientID, in.SourceKind, in.EventID})
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, string(key))
	return err
}
func decodeNotification(raw []byte) (ops.NotificationReceipt, error) {
	var out ops.NotificationReceipt
	if json.Unmarshal(raw, &out) != nil {
		return out, kernel.ErrConflict
	}
	return out, nil
}
func (s *Store) FindNotificationReceipt(ctx context.Context, in ops.NotificationRequest) (ops.NotificationReceipt, bool, error) {
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM ops_notification_receipts WHERE recipient_id=$1 AND source_kind=$2 AND event_id=$3`, in.RecipientID, in.SourceKind, in.EventID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ops.NotificationReceipt{}, false, nil
	}
	if err != nil {
		return ops.NotificationReceipt{}, false, err
	}
	out, err := decodeNotification(raw)
	return out, err == nil, err
}
func (s *Store) AppendNotificationReceipt(ctx context.Context, r ops.NotificationReceipt) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	v := r.Source
	_, err = s.tx.ExecContext(ctx, `INSERT INTO ops_notification_receipts(id,workspace_id,recipient_id,source_kind,event_id,video_task_id,project_id,scope_id,revision,cycle,kind,occurred_at,outcome,recorded_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9,$10,$11,$12,$13,$14,$15)`, r.ID, v.WorkspaceID, v.RecipientID, v.SourceKind, v.EventID, v.TaskID, v.ProjectID, v.ScopeID, v.Revision, v.Cycle, v.Kind, v.OccurredAt, r.Outcome, r.RecordedAt, raw)
	return err
}
func scanNotificationItem(row interface{ Scan(...any) error }) (ops.NotificationItem, error) {
	var raw []byte
	var read sql.NullTime
	err := row.Scan(&raw, &read)
	if err != nil {
		return ops.NotificationItem{}, err
	}
	receipt, err := decodeNotification(raw)
	if err != nil {
		return ops.NotificationItem{}, err
	}
	out := ops.NotificationItem{Receipt: receipt}
	if read.Valid {
		at := read.Time.UTC()
		out.ReadAt = &at
	}
	return out, nil
}

const notificationItemQuery = `SELECT n.document,r.read_at FROM ops_notification_receipts n LEFT JOIN ops_notification_reads r ON r.workspace_id=n.workspace_id AND r.recipient_id=n.recipient_id AND r.notification_id=n.id WHERE n.workspace_id=$1 AND n.recipient_id=$2 AND n.outcome='delivered'`

func (s *Store) ListNotifications(ctx context.Context, wid, uid string, after *ops.NotificationPosition, limit int) ([]ops.NotificationItem, time.Time, error) {
	query := notificationItemQuery
	args := []any{wid, uid}
	if after != nil {
		query += ` AND (n.recorded_at,n.id)<($3,$4::uuid)`
		args = append(args, after.RecordedAt, after.ID)
	}
	args = append(args, limit)
	query += ` ORDER BY n.recorded_at DESC,n.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, time.Time{}, err
	}
	out := []ops.NotificationItem{}
	for rows.Next() {
		item, err := scanNotificationItem(rows)
		if err != nil {
			rows.Close()
			return nil, time.Time{}, err
		}
		out = append(out, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, time.Time{}, err
	}
	at, err := s.NotificationNow(ctx)
	return out, at, err
}
func (s *Store) FindVisibleNotification(ctx context.Context, wid, uid, id string) (ops.NotificationItem, bool, error) {
	out, err := scanNotificationItem(s.tx.QueryRowContext(ctx, notificationItemQuery+` AND n.id=$3`, wid, uid, id))
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) MarkNotificationRead(ctx context.Context, wid, uid, id string) (time.Time, error) {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ops_notification_reads(workspace_id,recipient_id,notification_id,read_at) VALUES($1,$2,$3,clock_timestamp()) ON CONFLICT(notification_id) DO NOTHING`, wid, uid, id)
	if err != nil {
		return time.Time{}, err
	}
	var at time.Time
	err = s.tx.QueryRowContext(ctx, `SELECT read_at FROM ops_notification_reads WHERE workspace_id=$1 AND recipient_id=$2 AND notification_id=$3`, wid, uid, id).Scan(&at)
	return at.UTC(), err
}

var _ ops.NotificationEmissionStore = (*Store)(nil)
var _ ops.NotificationReadStore = (*Store)(nil)
