package workflowstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	"errors"
)

func (s *Store) FindRun(ctx context.Context, wid, confirmation string) (workflow.Run, bool, error) {
	var r workflow.Run
	err := s.tx.QueryRowContext(ctx, `SELECT r.id::text,j.id::text,r.workspace_id::text,r.project_id::text,r.video_task_id::text,r.confirmation_id::text,r.billing_unit_id::text,r.workflow_type,r.stage,r.project_revision,r.created_at,r.request_id::text
 FROM workflow_runs r JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.job_key='stage_start'
 WHERE r.workspace_id=$1 AND r.confirmation_id=$2 AND r.cycle=1 AND COALESCE(to_jsonb(r)->>'funding_kind','quote')='quote'`, wid, confirmation).Scan(&r.ID, &r.JobID, &r.WorkspaceID, &r.ProjectID, &r.VideoTaskID, &r.ConfirmationID, &r.UnitID, &r.WorkflowType, &r.Stage, &r.ProjectRevision, &r.CreatedAt, &r.RequestID)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, err == nil, err
}
func (s *Store) InsertRun(ctx context.Context, r workflow.Run) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_runs(id,workspace_id,project_id,video_task_id,confirmation_id,billing_unit_id,workflow_type,stage,project_revision,created_at,request_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, r.ID, r.WorkspaceID, r.ProjectID, r.VideoTaskID, r.ConfirmationID, r.UnitID, r.WorkflowType, r.Stage, r.ProjectRevision, r.CreatedAt, r.RequestID)
	return err
}
func (s *Store) InsertStartJob(ctx context.Context, r workflow.Run) error {
	kind := "stage_start"
	switch r.Stage {
	case workflow.TaskWaitRecoveryKind, workflow.MarketingRegenerationKind:
		kind = r.Stage
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_jobs(id,workspace_id,run_id,job_key,kind,created_at,next_run_at) VALUES($1,$2,$3,'stage_start',$4,$5,$5)`, r.JobID, r.WorkspaceID, r.ID, kind, r.CreatedAt)
	return err
}
func (s *Store) AppendRunReady(ctx context.Context, r workflow.Run) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_outbox(id,workspace_id,run_id,job_id,kind,occurred_at) VALUES($1,$2,$3,$4,'run_ready',$5)`, kernel.NewID(), r.WorkspaceID, r.ID, r.JobID, r.CreatedAt)
	return err
}

var _ workflow.RunStore = (*Store)(nil)

func (s *Store) FindRunTaskID(ctx context.Context, workspaceID, runID string) (string, error) {
	var taskID string
	err := s.tx.QueryRowContext(ctx, `SELECT video_task_id::text FROM workflow_task_run_sources WHERE workspace_id=$1 AND id=$2`, workspaceID, runID).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return taskID, err
}
