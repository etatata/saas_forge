package creationstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) ReadRepairRequestSource(ctx context.Context, wid, task string) (creation.RepairRequestSource, error) {
	var r creation.RepairRequestSource
	e := s.tx.QueryRowContext(ctx, `SELECT r.id::text,t.id::text,r.project_id::text,r.created_by::text,r.draft_id,r.draft_revision::text,r.skill_id::text,r.skill_version_id::text,r.workflow_type,t.kind,t.status,b.body_ciphertext FROM creation_requests r JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.request_id=r.id JOIN creation_request_bodies b ON b.workspace_id=r.workspace_id AND b.request_id=r.id WHERE t.workspace_id=$1 AND t.id=$2`, wid, task).Scan(&r.RequestID, &r.TaskID, &r.ProjectID, &r.ActorID, &r.DraftID, &r.DraftRevision, &r.SkillID, &r.SkillVersionID, &r.Workflow, &r.TaskKind, &r.TaskStatus, &r.Ciphertext)
	if errors.Is(e, sql.ErrNoRows) {
		e = kernel.ErrNotFound
	}
	return r, e
}
func (s *Store) FindRepairTaskOrigin(ctx context.Context, wid, id string) (creation.RepairTaskOrigin, bool, error) {
	var r creation.RepairTaskOrigin
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,project_id::text,source_task_id::text,source_request_id::text,source_work_version_id::text,quality_event_id::text,scope_digest,project_revision::text,child_task_id::text,child_request_id::text,input_digest,created_at FROM creation_task_repair_origins WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&r.ID, &r.WorkspaceID, &r.ProjectID, &r.SourceTaskID, &r.SourceRequestID, &r.SourceWorkVersionID, &r.QualityEventID, &r.ScopeDigest, &r.ProjectRevision, &r.TaskID, &r.RequestID, &r.InputDigest, &r.CreatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, e == nil, e
}
func (s *Store) InsertRepairTaskOrigin(ctx context.Context, r creation.RepairTaskOrigin) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_task_repair_origins(id,workspace_id,project_id,source_task_id,source_request_id,source_work_version_id,quality_event_id,scope_digest,project_revision,child_task_id,child_request_id,input_digest,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, r.ID, r.WorkspaceID, r.ProjectID, r.SourceTaskID, r.SourceRequestID, r.SourceWorkVersionID, r.QualityEventID, r.ScopeDigest, r.ProjectRevision, r.TaskID, r.RequestID, r.InputDigest, r.CreatedAt)
	if e != nil {
		return e
	}
	return s.appendEvent(ctx, r.WorkspaceID, r.TaskID, "platform_repair_admitted", []byte(`{"requestId":"`+r.ID+`"}`), r.CreatedAt)
}

var _ creation.RepairTaskStore = (*Store)(nil)
