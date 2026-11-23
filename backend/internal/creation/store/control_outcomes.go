package creationstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

// Lock only the project identity; local maintenance does not load any body.
func (s *Store) LockTaskProject(ctx context.Context, wid, task string) (string, error) {
	var project string
	e := s.tx.QueryRowContext(ctx, `SELECT p.id::text FROM projects p JOIN creation_video_tasks t ON t.workspace_id=p.workspace_id AND t.project_id=p.id WHERE t.workspace_id=$1 AND t.id=$2 FOR UPDATE OF p`, wid, task).Scan(&project)
	if errors.Is(e, sql.ErrNoRows) {
		e = kernel.ErrNotFound
	}
	return project, e
}

func (s *Store) TryLockProject(ctx context.Context, wid, project string) (bool, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE SKIP LOCKED`, wid, project).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
func (s *Store) FindTaskControlReceipt(ctx context.Context, wid, source string) (creation.TaskControlReceipt, bool, error) {
	var r creation.TaskControlReceipt
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,video_task_id::text,scope_id::text,source_event_id::text,kind,cycle,source_cycle,occurred_at,outcome,COALESCE(outcome_event_id::text,''),recorded_at FROM creation_task_control_receipts WHERE workspace_id=$1 AND source_event_id=$2`, wid, source).Scan(&r.WorkspaceID, &r.TaskID, &r.ScopeID, &r.SourceID, &r.Kind, &r.Cycle, &r.SourceCycle, &r.OccurredAt, &r.Outcome, &r.OutcomeEventID, &r.RecordedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	r.OccurredAt = r.OccurredAt.UTC()
	r.RecordedAt = r.RecordedAt.UTC()
	return r, e == nil, e
}
func (s *Store) InsertTaskControlReceipt(ctx context.Context, r creation.TaskControlReceipt) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_task_control_receipts(workspace_id,video_task_id,scope_id,source_event_id,kind,cycle,source_cycle,occurred_at,outcome,outcome_event_id,recorded_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11)`, r.WorkspaceID, r.TaskID, r.ScopeID, r.SourceID, r.Kind, r.Cycle, r.SourceCycle, r.OccurredAt, r.Outcome, r.OutcomeEventID, r.RecordedAt)
	return e
}
func (s *Store) TaskScopeClosed(ctx context.Context, wid, scope string) (bool, error) {
	var closed bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_task_control_receipts WHERE workspace_id=$1 AND scope_id=$2 AND outcome='applied' AND kind IN ('risk_closed','queue_expired','attempt_limit','scope_closed','canceled'))`, wid, scope).Scan(&closed)
	return closed, e
}
func (s *Store) CurrentTaskControlClosed(ctx context.Context, wid, task string) (bool, error) {
	var closed bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_video_tasks t JOIN creation_task_control_receipts c ON c.workspace_id=t.workspace_id AND c.video_task_id=t.id AND c.scope_id=t.execution_scope_id WHERE t.workspace_id=$1 AND t.id=$2 AND c.outcome='applied' AND c.kind IN ('risk_closed','queue_expired','attempt_limit','scope_closed','canceled'))`, wid, task).Scan(&closed)
	return closed, e
}

var _ creation.TaskControlStore = (*Store)(nil)
