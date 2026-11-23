package creationstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) InsertTaskWait(ctx context.Context, w creation.TaskWait) error {
	task, policy := w.Task, w.Policy
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_waits
 (id,workspace_id,video_task_id,scope_id,cycle,task_revision,task_status,kind,timeout_version,reminder_version,timeout_hours,reminder_hours,opened_at,remind_at,expires_at)
 VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, w.ID, task.WorkspaceID, task.TaskID, task.ScopeID, task.Cycle,
		task.Revision, task.Status, w.Kind, policy.TimeoutVersion, policy.ReminderVersion, policy.TimeoutHours, policy.ReminderHours, w.OpenedAt, w.RemindAt, w.ExpiresAt)
	return err
}

func (s *Store) HasTaskWaitReminder(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_task_wait_reminders WHERE wait_id=$1)`, id).Scan(&exists)
	return exists, err
}

func (s *Store) InsertTaskWaitReminder(ctx context.Context, id string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_wait_reminders(wait_id,occurred_at) VALUES($1,$2)`, id, at)
	return err
}

func (s *Store) TaskWaitReminderSource(ctx context.Context, wid, id string) (creation.TaskNotificationSource, error) {
	var out creation.TaskNotificationSource
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,recipient_id::text,event_id::text,video_task_id::text,project_id::text,
 COALESCE(scope_id::text,''),status,revision,cycle,occurred_at,is_current FROM creation_lock_wait_reminder($1,$2)`, wid, id).Scan(&out.WorkspaceID,
		&out.RecipientID, &out.EventID, &out.TaskID, &out.ProjectID, &out.ScopeID, &out.Status, &out.Revision, &out.Cycle, &out.OccurredAt, &out.Current)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return out, err
}

const currentTaskWaitJoin = ` FROM creation_task_waits w
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id AND t.outcome_revision=w.task_revision
  AND t.status=w.task_status AND t.execution_cycle=w.cycle AND t.execution_scope_id IS NOT DISTINCT FROM w.scope_id`

const actionableSampleWait = ` AND (w.kind<>'sample' OR NOT workflow_sample_wait_continued(w.workspace_id,w.scope_id,w.cycle))`

func (s *Store) SampleWaitContinued(ctx context.Context, wid, scope string, cycle int64) (bool, error) {
	var continued bool
	err := s.tx.QueryRowContext(ctx, `SELECT workflow_sample_wait_continued($1,$2,$3)`, wid, scope, cycle).Scan(&continued)
	return continued, err
}

func (s *Store) FindDueTaskWaitReminder(ctx context.Context) (string, string, bool, error) {
	var wid, id string
	err := s.tx.QueryRowContext(ctx, `SELECT w.workspace_id::text,w.id::text`+currentTaskWaitJoin+`
 WHERE w.remind_at<=clock_timestamp() AND w.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT 1 FROM creation_task_wait_reminders r WHERE r.wait_id=w.id)`+actionableSampleWait+`
 ORDER BY w.remind_at,w.id LIMIT 1 FOR UPDATE OF t SKIP LOCKED`).Scan(&wid, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return wid, id, err == nil, err
}

func (s *Store) FindFirstQuoteWaitExpiry(ctx context.Context, task creation.TaskOutcome) (string, error) {
	var event string
	err := s.tx.QueryRowContext(ctx, `SELECT e.id::text FROM creation_task_outcome_events e
 JOIN creation_task_waits w ON w.id=e.wait_id JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.revision=$3 AND e.scope_id IS NULL AND e.cycle=0
 AND e.status='user_not_continued' AND w.kind='quote'`, task.WorkspaceID, task.TaskID, task.Revision).Scan(&event)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrConflict
	}
	return event, err
}

// FindDueTaskWait locks the project before the expiry transition locks the task.
func (s *Store) FindDueTaskWait(ctx context.Context) (string, string, bool, error) {
	var wid, id string
	err := s.tx.QueryRowContext(ctx, `SELECT w.workspace_id::text,w.id::text`+currentTaskWaitJoin+`
 JOIN projects p ON p.workspace_id=t.workspace_id AND p.id=t.project_id
 WHERE w.expires_at<=statement_timestamp()`+actionableSampleWait+`
 ORDER BY w.expires_at,w.id LIMIT 1 FOR UPDATE OF p SKIP LOCKED`).Scan(&wid, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return wid, id, err == nil, err
}

// CurrentTaskWaitDeadline reads the frozen current wait under the caller's project lock.
func (s *Store) CurrentTaskWaitDeadline(ctx context.Context, wid, task string, kind creation.TaskWaitKind) (time.Time, error) {
	var deadline time.Time
	if supported, err := s.supportsTaskWaits(ctx); err != nil || !supported {
		return deadline, err
	}
	err := s.tx.QueryRowContext(ctx, `SELECT w.expires_at`+currentTaskWaitJoin+`
 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.kind=$3`, wid, task, kind).Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return deadline, err
}

func (s *Store) FirstQuoteWaitDeadline(ctx context.Context, wid, task string, revision int64) (time.Time, error) {
	var deadline time.Time
	if supported, err := s.supportsTaskWaits(ctx); err != nil || !supported {
		return deadline, err
	}
	err := s.tx.QueryRowContext(ctx, `SELECT w.expires_at FROM creation_task_waits w
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
 WHERE w.workspace_id=$1 AND w.video_task_id=$2 AND w.task_revision=$3 AND w.kind='quote' AND w.scope_id IS NULL
 AND ((t.outcome_revision=w.task_revision AND t.status=w.task_status AND t.execution_scope_id IS NULL AND t.execution_cycle=0)
  OR EXISTS(SELECT 1 FROM creation_task_outcome_events e WHERE e.wait_id=w.id))`, wid, task, revision).Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return deadline, err
}

// Historical executions can be replayed against the schema that created
// them. Before wait tracking existed there was no persisted deadline.
func (s *Store) supportsTaskWaits(ctx context.Context) (bool, error) {
	var supported bool
	err := s.tx.QueryRowContext(ctx, `SELECT to_regclass(quote_ident(current_schema())||'.creation_task_waits') IS NOT NULL`).Scan(&supported)
	return supported, err
}

func (s *Store) ReadTaskWaitExpiry(ctx context.Context, wid, id string) (creation.TaskWaitExpiry, error) {
	var e creation.TaskWaitExpiry
	err := s.tx.QueryRowContext(ctx, `SELECT e.id::text,e.wait_id::text,e.workspace_id::text,e.video_task_id::text,t.project_id::text,
 COALESCE(e.scope_id::text,''),e.revision,e.cycle FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 WHERE e.workspace_id=$1 AND e.id=$2 AND e.wait_id IS NOT NULL AND e.status='user_not_continued'`, wid, id).Scan(&e.EventID, &e.WaitID, &e.WorkspaceID,
		&e.TaskID, &e.ProjectID, &e.ScopeID, &e.Revision, &e.Cycle)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return e, err
}

func (s *Store) FindCurrentScopedTaskWaitExpiry(ctx context.Context, current creation.TaskOutcome) (string, error) {
	if current.Status != "user_not_continued" || current.ScopeID == "" {
		return "", kernel.ErrConflict
	}
	var event string
	err := s.tx.QueryRowContext(ctx, `SELECT e.id::text FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.revision=$3 AND e.scope_id=$4 AND e.cycle=$5
 AND e.status='user_not_continued' AND e.wait_id IS NOT NULL`, current.WorkspaceID, current.TaskID, current.Revision, current.ScopeID, current.Cycle).Scan(&event)
	if errors.Is(err, sql.ErrNoRows) {
		return "", kernel.ErrConflict
	}
	return event, err
}

// ListProjectTaskWaitRecoveryCandidates reads the current matched expiry for
// supported partial completion, storyboard and sample waits. Funding is checked on offer read.
func (s *Store) ListProjectTaskWaitRecoveryCandidates(ctx context.Context, wid, project, after string, limit int, includeSamples bool, excludedScopes []string) ([]creation.TaskWaitRecoveryCandidate, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT t.id::text,e.recorded_at FROM creation_video_tasks t
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id AND r.workflow_type='marketing_video'
 JOIN creation_task_outcome_events e ON e.workspace_id=t.workspace_id AND e.video_task_id=t.id
  AND e.revision=t.outcome_revision AND e.scope_id=t.execution_scope_id AND e.cycle=t.execution_cycle AND e.status=t.status
 JOIN creation_task_waits w ON w.id=e.wait_id
 JOIN creation_task_execution_scopes s ON s.workspace_id=t.workspace_id AND s.root_job_id=t.execution_scope_id
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.status='user_not_continued'
  AND (w.kind='recovery' OR (w.kind='storyboard' AND s.command_kind IN ('stage_start','wait_recovery','marketing_regeneration') AND s.phase='preview')
   OR ($5 AND w.kind='sample' AND s.command_kind='storyboard_production' AND s.phase='production'))
  AND (NULLIF($3,'')::uuid IS NULL OR t.id>NULLIF($3,'')::uuid)
  AND t.execution_scope_id::text<>ALL(COALESCE($6::text[],ARRAY[]::text[]))
 ORDER BY t.id LIMIT $4`, wid, project, after, limit, includeSamples, excludedScopes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]creation.TaskWaitRecoveryCandidate, 0, limit)
	for rows.Next() {
		var item creation.TaskWaitRecoveryCandidate
		if err := rows.Scan(&item.VideoTaskID, &item.ExpiredAt); err != nil {
			return nil, err
		}
		item.ExpiredAt = item.ExpiredAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) HasScopedTaskWaitReturn(ctx context.Context, wid, task, event string) (bool, error) {
	var resumed bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.resume_expiry_event_id=$3 AND e.scope_id IS NOT NULL AND e.status='queued')`, wid, task, event).Scan(&resumed)
	return resumed, err
}

func (s *Store) ReadTaskWait(ctx context.Context, wid, id string) (creation.TaskWait, error) {
	var w creation.TaskWait
	task, p := &w.Task, &w.Policy
	err := s.tx.QueryRowContext(ctx, `SELECT w.id::text,w.workspace_id::text,w.video_task_id::text,t.project_id::text,t.request_id::text,
 t.kind,w.task_status,COALESCE(w.scope_id::text,''),w.cycle,w.task_revision,w.kind,w.timeout_version,w.reminder_version,
 w.timeout_hours,w.reminder_hours,w.opened_at,w.remind_at,w.expires_at FROM creation_task_waits w JOIN creation_video_tasks t
 ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id WHERE w.workspace_id=$1 AND w.id=$2`, wid, id).Scan(&w.ID, &task.WorkspaceID,
		&task.TaskID, &task.ProjectID, &task.RequestID, &task.Kind, &task.Status, &task.ScopeID, &task.Cycle, &task.Revision, &w.Kind,
		&p.TimeoutVersion, &p.ReminderVersion, &p.TimeoutHours, &p.ReminderHours, &w.OpenedAt, &w.RemindAt, &w.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return w, err
}

var _ creation.TaskWaitStore = (*Store)(nil)
var _ creation.TaskWaitExpiryStore = (*Store)(nil)
var _ creation.TaskWaitReminderStore = (*Store)(nil)

func (s *Store) IsFirstQuoteInputWaitExpiry(ctx context.Context, task creation.TaskOutcome) (bool, error) {
	var found bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM creation_task_outcome_events e JOIN creation_task_waits w ON w.id=e.wait_id
 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.revision=$3 AND e.scope_id IS NULL AND e.cycle=0
 AND e.status='user_not_continued' AND w.kind='input')`, task.WorkspaceID, task.TaskID, task.Revision).Scan(&found)
	return found, err
}

func (s *Store) LatestFirstQuoteInputWait(ctx context.Context, wid, task string) (int64, time.Time, error) {
	if supported, err := s.supportsTaskWaits(ctx); err != nil || !supported {
		return 0, time.Time{}, err
	}
	var revision int64
	var opened time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT task_revision,opened_at FROM creation_task_waits
 WHERE workspace_id=$1 AND video_task_id=$2 AND scope_id IS NULL AND cycle=0 AND kind='input'
 ORDER BY task_revision DESC LIMIT 1`, wid, task).Scan(&revision, &opened)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return revision, opened, err
}

func (s *Store) InputActionWaitDeadline(ctx context.Context, wid, task, action string) (*time.Time, error) {
	var deadline time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT w.expires_at FROM creation_task_outcome_events e
 JOIN creation_task_waits w ON w.workspace_id=e.workspace_id AND w.video_task_id=e.video_task_id
  AND w.task_revision=e.revision AND w.task_status=e.status AND w.scope_id IS NULL AND w.cycle=0
 WHERE e.workspace_id=$1 AND e.video_task_id=$2 AND e.input_action_id=$3`, wid, task, action).Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &deadline, nil
}
