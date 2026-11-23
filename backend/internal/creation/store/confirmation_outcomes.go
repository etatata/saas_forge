package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"errors"
	"time"
)

func (s *Store) LockOutcomeTask(ctx context.Context, wid, task string) (creation.TaskIdentity, error) {
	var out creation.TaskIdentity
	err := s.tx.QueryRowContext(ctx, `SELECT project_id::text,kind,status FROM creation_video_tasks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, task).Scan(&out.ProjectRef, &out.Kind, &out.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}
func (s *Store) FindQueuedConfirmation(ctx context.Context, wid, confirmation string) (creation.QueuedConfirmation, bool, error) {
	var q creation.QueuedConfirmation
	err := s.tx.QueryRowContext(ctx, `SELECT t.project_id::text,e.video_task_id::text,e.confirmation_id::text,e.billing_unit_id::text,e.run_id::text,e.actor_id::text FROM creation_task_events e JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id WHERE e.workspace_id=$1 AND e.confirmation_id=$2 AND e.kind='stage_queued'`, wid, confirmation).Scan(&q.ProjectID, &q.TaskID, &q.ConfirmationID, &q.UnitID, &q.RunID, &q.ActorID)
	if errors.Is(err, sql.ErrNoRows) {
		return q, false, nil
	}
	return q, err == nil, err
}
func (s *Store) QueueTask(ctx context.Context, wid, task string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE creation_video_tasks SET status='queued',updated_at=$1 WHERE workspace_id=$2 AND id=$3 AND status='awaiting_confirmation'`, at, wid, task)
	return err
}
func (s *Store) InsertQueuedConfirmation(ctx context.Context, wid, task string, q creation.QueuedConfirmation, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,occurred_at,recorded_at,confirmation_id,billing_unit_id,run_id,actor_id) VALUES($1,$2,$3,'stage_queued',$4,$4,$5,$6,$7,$8)`, kernel.NewID(), wid, task, at, q.ConfirmationID, q.UnitID, q.RunID, q.ActorID)
	return err
}
func (s *Store) InsertRejectedConfirmation(ctx context.Context, wid, task string, r creation.RejectedConfirmation, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,reason_code,occurred_at,recorded_at,confirmation_id,billing_unit_id,actor_id,action_digest) VALUES($1,$2,$3,'confirmation_rejected',$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (workspace_id,confirmation_id,billing_unit_id,actor_id,action_digest,reason_code) WHERE kind='confirmation_rejected' DO NOTHING`, kernel.NewID(), wid, task, r.ReasonCode, r.OccurredAt, at, r.ConfirmationID, r.UnitID, r.ActorID, r.ActionDigest)
	return err
}

var _ creation.ConfirmationOutcomeStore = (*Store)(nil)
