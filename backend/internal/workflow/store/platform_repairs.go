package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) FindPlatformRepairRun(ctx context.Context, wid, id string) (workflow.PlatformRepairCommand, bool, error) {
	var c workflow.PlatformRepairCommand
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT c.document FROM workflow_platform_repair_commands c WHERE c.workspace_id=$1 AND c.repair_id=$2`, wid, id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return c, false, nil
	}
	if e != nil {
		return c, false, e
	}
	e = json.Unmarshal(raw, &c)
	if e != nil {
		return c, false, e
	}
	digest, e := workflow.PlatformRepairCommandDigest(c)
	if e != nil {
		return c, false, e
	}
	if digest != c.Digest {
		return c, false, kernel.ErrConflict
	}
	return c, true, nil
}
func (s *Store) InsertPlatformRepairRun(ctx context.Context, c workflow.PlatformRepairCommand) error {
	r := c.Run
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_runs(id,workspace_id,project_id,video_task_id,confirmation_id,billing_unit_id,workflow_type,stage,project_revision,created_at,request_id,funding_kind,repair_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'platform_repair',$12)`, r.ID, r.WorkspaceID, r.ProjectID, r.VideoTaskID, r.ConfirmationID, r.UnitID, r.WorkflowType, r.Stage, r.ProjectRevision, r.CreatedAt, r.RequestID, c.ID)
	return e
}
func (s *Store) InsertPlatformRepairCommand(ctx context.Context, c workflow.PlatformRepairCommand) error {
	raw, e := json.Marshal(c)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO workflow_platform_repair_commands(workspace_id,repair_id,run_id,root_job_id,source_run_id,source_root_job_id,source_document_digest,compiler_rule,snapshot,document,command_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, c.Run.WorkspaceID, c.ID, c.Run.ID, c.Run.JobID, c.SourceRunID, c.SourceRootJobID, c.SourceDocumentDigest, c.CompilerRule, []byte(c.Snapshot), raw, c.Digest)
	return e
}

var _ workflow.PlatformRepairRunStore = (*Store)(nil)
