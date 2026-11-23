package creationreadmodel

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

type taskNotificationQueries struct{ tx *sql.Tx }

func TaskNotificationQueries(tx *sql.Tx) creation.TaskNotificationQueries {
	return &taskNotificationQueries{tx: tx}
}
func (s *taskNotificationQueries) LockTaskNotificationSource(ctx context.Context, wid, event string) (creation.TaskNotificationSource, error) {
	var out creation.TaskNotificationSource
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,recipient_id::text,event_id::text,video_task_id::text,project_id::text,scope_id::text,status,revision,cycle,occurred_at,is_current,control_kind FROM creation_lock_notification_source($1,$2)`, wid, event).Scan(&out.WorkspaceID, &out.RecipientID, &out.EventID, &out.TaskID, &out.ProjectID, &out.ScopeID, &out.Status, &out.Revision, &out.Cycle, &out.OccurredAt, &out.Current, &out.ControlKind)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	out.OccurredAt = out.OccurredAt.UTC()
	return out, err
}

// The queue only scans immutable owner metadata. Current task state is locked
// separately for the one selected event; no batch of task locks is acquired.
const taskNotificationQueueFrom = ` FROM creation_task_outcome_outbox o
 JOIN creation_task_outcome_events e ON e.id=o.event_id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE e.scope_id IS NOT NULL AND r.created_by IS NOT NULL AND (e.status IN ('succeeded','awaiting_input','awaiting_confirmation','failed') OR e.control_kind<>'')`

func (s *taskNotificationQueries) NotificationHighWater(ctx context.Context) (*creation.TaskNotificationPosition, error) {
	var out creation.TaskNotificationPosition
	err := s.tx.QueryRowContext(ctx, `SELECT o.occurred_at,o.event_id::text`+taskNotificationQueueFrom+` ORDER BY o.occurred_at DESC,o.event_id DESC LIMIT 1`).Scan(&out.OccurredAt, &out.EventID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.OccurredAt = out.OccurredAt.UTC()
	return &out, nil
}
func (s *taskNotificationQueries) NextNotification(ctx context.Context, after *creation.TaskNotificationPosition, upper creation.TaskNotificationPosition) (creation.TaskNotificationCandidate, bool, error) {
	query := `SELECT e.workspace_id::text,o.event_id::text,o.occurred_at` + taskNotificationQueueFrom + ` AND (o.occurred_at,o.event_id)<=($1,$2::uuid)`
	args := []any{upper.OccurredAt, upper.EventID}
	if after != nil {
		query += ` AND (o.occurred_at,o.event_id)>($3,$4::uuid)`
		args = append(args, after.OccurredAt, after.EventID)
	}
	query += ` ORDER BY o.occurred_at,o.event_id LIMIT 1`
	var out creation.TaskNotificationCandidate
	err := s.tx.QueryRowContext(ctx, query, args...).Scan(&out.WorkspaceID, &out.EventID, &out.OccurredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.OccurredAt = out.OccurredAt.UTC()
	return out, err == nil, err
}
