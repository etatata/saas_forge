package opsstore

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
)

func (s *Store) LockNotificationSweep(ctx context.Context) (ops.NotificationSweep, error) {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO ops_notification_sweeps(source_kind,revision)VALUES('task_outcome',0) ON CONFLICT(source_kind) DO NOTHING`); err != nil {
		return ops.NotificationSweep{}, err
	}
	var out ops.NotificationSweep
	var afterAt, upperAt sql.NullTime
	var afterID, upperID sql.NullString
	err := s.tx.QueryRowContext(ctx, `SELECT revision,after_at,after_event_id::text,upper_at,upper_event_id::text FROM ops_notification_sweeps WHERE source_kind='task_outcome' FOR UPDATE`).Scan(&out.Revision, &afterAt, &afterID, &upperAt, &upperID)
	if err != nil {
		return out, err
	}
	if afterAt.Valid != afterID.Valid || upperAt.Valid != upperID.Valid {
		return out, kernel.ErrConflict
	}
	if afterAt.Valid {
		out.After = &ops.NotificationEventPosition{OccurredAt: afterAt.Time.UTC(), EventID: afterID.String}
	}
	if upperAt.Valid {
		out.Upper = &ops.NotificationEventPosition{OccurredAt: upperAt.Time.UTC(), EventID: upperID.String}
	}
	return out, nil
}
func (s *Store) SaveNotificationSweep(ctx context.Context, expected int64, next ops.NotificationSweep) error {
	var afterAt, afterID, upperAt, upperID any
	if next.After != nil {
		afterAt, afterID = next.After.OccurredAt, next.After.EventID
	}
	if next.Upper != nil {
		upperAt, upperID = next.Upper.OccurredAt, next.Upper.EventID
	}
	result, err := s.tx.ExecContext(ctx, `UPDATE ops_notification_sweeps SET revision=$1,after_at=$2,after_event_id=$3,upper_at=$4,upper_event_id=$5 WHERE source_kind='task_outcome' AND revision=$6`, next.Revision, afterAt, afterID, upperAt, upperID, expected)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return kernel.ErrConflict
	}
	return nil
}

var _ ops.NotificationSweepStore = (*Store)(nil)
