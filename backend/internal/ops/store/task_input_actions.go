package opsstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/ops"
)

const taskInputActionColumns = `id::text,workspace_id::text,project_id::text,video_task_id::text,
 kind,actor_id::text,recipient_id::text,action_id::text,COALESCE(request_id::text,''),
 COALESCE(submission_id::text,''),task_revision,body,decision,recorded_at`

func scanTaskInputAction(row *sql.Row) (*ops.TaskInputAction, error) {
	var a ops.TaskInputAction
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.ProjectID, &a.TaskID, &a.Kind, &a.ActorID, &a.RecipientID,
		&a.ActionID, &a.RequestID, &a.SubmissionID, &a.Revision, &a.Text, &a.Decision, &a.RecordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (s *Store) FindTaskInputReplay(ctx context.Context, a ops.TaskInputAction) (*ops.TaskInputAction, error) {
	return scanTaskInputAction(s.tx.QueryRowContext(ctx, `SELECT `+taskInputActionColumns+` FROM ops_task_input_actions
 WHERE workspace_id=$1 AND video_task_id=$2 AND actor_id=$3 AND kind=$4 AND action_id=$5`, a.WorkspaceID, a.TaskID, a.ActorID, a.Kind, a.ActionID))
}

func (s *Store) LatestTaskInputAction(ctx context.Context, target ops.TaskInputTarget, kind, request, submission string) (*ops.TaskInputAction, error) {
	return scanTaskInputAction(s.tx.QueryRowContext(ctx, `SELECT `+taskInputActionColumns+` FROM ops_task_input_actions
 WHERE workspace_id=$1 AND project_id=$2 AND video_task_id=$3 AND kind=$4
 AND request_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
 AND ($6='' OR submission_id=NULLIF($6,'')::uuid)
 ORDER BY sequence DESC LIMIT 1`, target.WorkspaceID, target.ProjectID, target.TaskID, kind, request, submission))
}

func (s *Store) InsertTaskInputAction(ctx context.Context, a ops.TaskInputAction) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ops_task_input_actions
 (id,workspace_id,project_id,video_task_id,kind,actor_id,recipient_id,action_id,request_id,submission_id,task_revision,body,decision,recorded_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::uuid,NULLIF($10,'')::uuid,$11,$12,$13,$14)`,
		a.ID, a.WorkspaceID, a.ProjectID, a.TaskID, a.Kind, a.ActorID, a.RecipientID, a.ActionID,
		a.RequestID, a.SubmissionID, a.Revision, a.Text, a.Decision, a.RecordedAt)
	return err
}

func (s *Store) ListTaskInputTasks(ctx context.Context, wid, project, recipient string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT video_task_id::text FROM ops_task_input_actions
 WHERE workspace_id=$1 AND project_id=$2 AND recipient_id=$3 AND kind='request' ORDER BY video_task_id::text`, wid, project, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
