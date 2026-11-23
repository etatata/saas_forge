package creationstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

const outcomeColumns = `workspace_id::text,id::text,project_id::text,request_id::text,kind,status,COALESCE(execution_scope_id::text,''),execution_cycle,outcome_revision`

func scanTaskOutcome(row *sql.Row) (creation.TaskOutcome, error) {
	var t creation.TaskOutcome
	err := row.Scan(&t.WorkspaceID, &t.TaskID, &t.ProjectID, &t.RequestID, &t.Kind, &t.Status, &t.ScopeID, &t.Cycle, &t.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return t, err
}
func (s *Store) ReadTaskOutcome(ctx context.Context, wid, task string) (creation.TaskOutcome, error) {
	return scanTaskOutcome(s.tx.QueryRowContext(ctx, `SELECT `+outcomeColumns+` FROM creation_video_tasks WHERE workspace_id=$1 AND id=$2`, wid, task))
}
func (s *Store) LockTaskOutcome(ctx context.Context, wid, task string) (creation.TaskOutcome, error) {
	return scanTaskOutcome(s.tx.QueryRowContext(ctx, `SELECT `+outcomeColumns+` FROM creation_video_tasks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, task))
}
func (s *Store) FindLatestPreviewScope(ctx context.Context, wid, task string) (creation.ExecutionScope, bool, error) {
	var root string
	err := s.tx.QueryRowContext(ctx, `SELECT root_job_id::text FROM creation_task_execution_scopes WHERE workspace_id=$1 AND video_task_id=$2 AND phase='preview' ORDER BY sequence DESC LIMIT 1`, wid, task).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return creation.ExecutionScope{}, false, nil
	}
	if err != nil {
		return creation.ExecutionScope{}, false, err
	}
	return s.FindExecutionScope(ctx, wid, root)
}
func (s *Store) FindExecutionScope(ctx context.Context, wid, root string) (creation.ExecutionScope, bool, error) {
	var a creation.ExecutionScope
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,video_task_id::text,project_id::text,request_id::text,run_id::text,root_job_id::text,command_kind,command_id::text,phase,sequence,created_at FROM creation_task_execution_scopes WHERE workspace_id=$1 AND root_job_id=$2`, wid, root).Scan(&a.WorkspaceID, &a.TaskID, &a.ProjectID, &a.RequestID, &a.RunID, &a.RootJobID, &a.CommandKind, &a.CommandID, &a.Phase, &a.Sequence, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, err == nil, err
}
func (s *Store) InsertExecutionScope(ctx context.Context, a creation.ExecutionScope) (creation.ExecutionScope, error) {
	err := s.tx.QueryRowContext(ctx, `INSERT INTO creation_task_execution_scopes(workspace_id,video_task_id,project_id,request_id,run_id,root_job_id,command_kind,command_id,phase,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING sequence`, a.WorkspaceID, a.TaskID, a.ProjectID, a.RequestID, a.RunID, a.RootJobID, a.CommandKind, a.CommandID, a.Phase, a.CreatedAt).Scan(&a.Sequence)
	return a, err
}
func (s *Store) AppendTaskOutcome(ctx context.Context, old creation.TaskOutcome, e creation.TaskOutcomeEvent) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE creation_video_tasks SET status=$1,execution_scope_id=NULLIF($2,'')::uuid,execution_cycle=$3,outcome_revision=$4,updated_at=$5 WHERE workspace_id=$6 AND id=$7 AND outcome_revision=$8 AND status=$9`, e.Status, e.ScopeID, e.Cycle, e.Revision, e.RecordedAt, e.WorkspaceID, e.TaskID, old.Revision, old.Status)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return kernel.ErrConflict
	}
	if e.InputActionID != "" {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_events(id,workspace_id,video_task_id,cycle,revision,previous_status,status,recorded_at,input_action_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, e.ID, e.WorkspaceID, e.TaskID, e.Cycle, e.Revision, e.PreviousStatus, e.Status, e.RecordedAt, e.InputActionID)
	} else if e.ResumeExpiryEventID != "" {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_events(id,workspace_id,video_task_id,scope_id,cycle,revision,previous_status,status,recorded_at,resume_expiry_event_id) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10)`, e.ID, e.WorkspaceID, e.TaskID, e.ScopeID, e.Cycle, e.Revision, e.PreviousStatus, e.Status, e.RecordedAt, e.ResumeExpiryEventID)
	} else if e.WaitID != "" {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_events(id,workspace_id,video_task_id,scope_id,cycle,revision,previous_status,status,recorded_at,wait_id) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10)`, e.ID, e.WorkspaceID, e.TaskID, e.ScopeID, e.Cycle, e.Revision, e.PreviousStatus, e.Status, e.RecordedAt, e.WaitID)
	} else {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_events(id,workspace_id,video_task_id,scope_id,cycle,revision,previous_status,status,recorded_at,control_source_id,control_kind) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11)`, e.ID, e.WorkspaceID, e.TaskID, e.ScopeID, e.Cycle, e.Revision, e.PreviousStatus, e.Status, e.RecordedAt, e.ControlSourceID, e.ControlKind)
	}
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_outbox(event_id,occurred_at) VALUES($1,$2)`, e.ID, e.RecordedAt)
	return err
}
func (s *Store) FindFinalTaskOutput(ctx context.Context, wid, root string, cycle int64) (creation.FinalTaskOutput, bool, error) {
	var f creation.FinalTaskOutput
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,scope_id::text,work_version_id::text,result_id::text,cycle FROM creation_task_final_outputs WHERE workspace_id=$1 AND scope_id=$2 AND cycle<=$3 ORDER BY cycle DESC LIMIT 1`, wid, root, cycle).Scan(&f.WorkspaceID, &f.ScopeID, &f.WorkVersionID, &f.ResultID, &f.Cycle)
	if errors.Is(err, sql.ErrNoRows) {
		return f, false, nil
	}
	return f, err == nil, err
}
func (s *Store) InsertFinalTaskOutput(ctx context.Context, f creation.FinalTaskOutput) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_final_outputs(workspace_id,scope_id,work_version_id,result_id,cycle) VALUES($1,$2,$3,$4,$5)`, f.WorkspaceID, f.ScopeID, f.WorkVersionID, f.ResultID, f.Cycle)
	return err
}
func (s *Store) FindTaskOutcomeInbox(ctx context.Context, wid, kind, id string) (string, string, bool, error) {
	var task, outcome string
	err := s.tx.QueryRowContext(ctx, `SELECT video_task_id::text,outcome FROM creation_task_outcome_inbox WHERE workspace_id=$1 AND source_kind=$2 AND source_id=$3`, wid, kind, id).Scan(&task, &outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return task, outcome, err == nil, err
}
func (s *Store) InsertTaskOutcomeInbox(ctx context.Context, wid, task, kind, id, outcome string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_outcome_inbox(workspace_id,video_task_id,source_kind,source_id,outcome,recorded_at) VALUES($1,$2,$3,$4,$5,clock_timestamp())`, wid, task, kind, id, outcome)
	return err
}

var _ creation.TaskOutcomeStore = (*Store)(nil)
var _ creation.TaskOutcomeRecorder = (*Store)(nil)
