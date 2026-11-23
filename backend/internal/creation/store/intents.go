package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
)

func (s *Store) ReadTask(ctx context.Context, wid, id string) (creation.TaskIdentity, bool, error) {
	var out creation.TaskIdentity
	err := s.tx.QueryRowContext(ctx, `SELECT t.project_id::text,t.kind,t.status,r.workflow_type,r.id::text,COALESCE(r.skill_version_id::text,''),EXISTS(SELECT 1 FROM creation_task_events e WHERE e.workspace_id=t.workspace_id AND e.video_task_id=t.id AND e.kind='platform_repair_admitted') FROM creation_video_tasks t JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id WHERE t.workspace_id=$1 AND t.id=$2`, wid, id).Scan(&out.ProjectRef, &out.Kind, &out.Status, &out.WorkflowType, &out.RequestID, &out.SkillVersionID, &out.CoveredRepair)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) LockStage(ctx context.Context, wid, task, stage string) (creation.StageHead, error) {
	var out creation.StageHead
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO creation_stages(workspace_id,video_task_id,stage) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, wid, task, stage); err != nil {
		return out, err
	}
	var id sql.NullString
	err := s.tx.QueryRowContext(ctx, `SELECT ordinal,current_confirmation_id::text FROM creation_stages WHERE workspace_id=$1 AND video_task_id=$2 AND stage=$3 FOR UPDATE`, wid, task, stage).Scan(&out.Ordinal, &id)
	out.ConfirmationID = id.String
	return out, err
}
func scanIntent(row *sql.Row) (creation.StageIntent, bool, error) {
	var out creation.StageIntent
	err := row.Scan(&out.WorkspaceID, &out.ConfirmationID, &out.VideoTaskID, &out.ProjectRef, &out.ProjectRevision, &out.Stage, &out.Ordinal, &out.CreatedAt, &out.Superseded)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return out, err == nil, err
}

const intentColumns = `c.workspace_id::text,c.id::text,c.video_task_id::text,c.project_id::text,c.project_revision::text,c.stage,c.ordinal::text,c.created_at,c.superseded_at IS NOT NULL`

func (s *Store) FindIntent(ctx context.Context, wid, id string) (creation.StageIntent, bool, error) {
	return scanIntent(s.tx.QueryRowContext(ctx, `SELECT `+intentColumns+` FROM creation_confirmations c WHERE c.workspace_id=$1 AND c.id=$2`, wid, id))
}
func (s *Store) FindIntentAction(ctx context.Context, wid, uid, key string) (creation.StageIntent, bool, error) {
	return scanIntent(s.tx.QueryRowContext(ctx, `SELECT `+intentColumns+` FROM creation_confirmation_actions a JOIN creation_confirmations c ON c.workspace_id=a.workspace_id AND c.id=a.confirmation_id WHERE a.workspace_id=$1 AND a.actor_id=$2 AND a.business_key=$3`, wid, uid, key))
}
func (s *Store) InsertIntent(ctx context.Context, wid string, record creation.IntentRecord) error {
	in := record.Intent
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO creation_confirmations(id,workspace_id,project_id,video_task_id,stage,ordinal,project_revision,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, in.ConfirmationID, wid, in.ProjectRef, in.VideoTaskID, in.Stage, in.Ordinal, in.ProjectRevision, record.ActorID, in.CreatedAt); err != nil {
		return err
	}
	result, err := s.tx.ExecContext(ctx, `UPDATE creation_stages SET ordinal=$1,current_confirmation_id=$2 WHERE workspace_id=$3 AND video_task_id=$4 AND stage=$5 AND ordinal=$6`, in.Ordinal, in.ConfirmationID, wid, in.VideoTaskID, in.Stage, record.PreviousOrdinal)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return identity.ErrConflict
	}
	if record.PreviousID != "" {
		if _, err := s.tx.ExecContext(ctx, `UPDATE creation_confirmations SET superseded_at=$1 WHERE workspace_id=$2 AND id=$3 AND superseded_at IS NULL`, in.CreatedAt, wid, record.PreviousID); err != nil {
			return err
		}
	}
	if record.Key != "" {
		result, err := s.tx.ExecContext(ctx, `INSERT INTO creation_confirmation_actions(workspace_id,actor_id,business_key,video_task_id,stage,confirmation_id) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, wid, record.ActorID, record.Key, in.VideoTaskID, in.Stage, in.ConfirmationID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return identity.ErrConflict
		}
	}
	raw, err := json.Marshal(map[string]string{"confirmationId": in.ConfirmationID, "stage": in.Stage, "ordinal": in.Ordinal, "projectRevision": in.ProjectRevision})
	if err != nil {
		return err
	}
	return s.appendEvent(ctx, wid, in.VideoTaskID, "confirmation_prepared", raw, in.CreatedAt)
}
