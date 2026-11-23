package creationstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
)

func (s *Store) ReadExecutionRequest(ctx context.Context, in creation.RequestExecutionIdentity) (creation.ExecutionRequestSource, bool, error) {
	var out creation.ExecutionRequestSource
	err := s.tx.QueryRowContext(ctx, `SELECT r.workspace_id::text,r.project_id::text,t.id::text,r.id::text,r.workflow_type,r.created_by::text,r.skill_version_id::text,r.draft_revision::text,b.body_ciphertext FROM creation_requests r JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.request_id=r.id AND t.project_id=r.project_id JOIN creation_request_bodies b ON b.workspace_id=r.workspace_id AND b.request_id=r.id AND b.created_by=r.created_by WHERE r.workspace_id=$1 AND r.project_id=$2 AND t.id=$3 AND r.id=$4 AND r.workflow_type=$5`, in.WorkspaceID, in.ProjectID, in.TaskID, in.RequestID, in.WorkflowType).Scan(&out.Identity.WorkspaceID, &out.Identity.ProjectID, &out.Identity.TaskID, &out.Identity.RequestID, &out.Identity.WorkflowType, &out.ActorID, &out.SkillVersionID, &out.Revision, &out.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}

// ReadExecutionRequestOrigin deliberately omits the private body and its key.
// Internal disposition maintenance can verify accepted lineage after revocation
// without granting generation, private-input access, or a merchant principal.
func (s *Store) ReadExecutionRequestOrigin(ctx context.Context, in creation.RequestExecutionIdentity) (creation.ExecutionRequestSource, bool, error) {
	var out creation.ExecutionRequestSource
	e := s.tx.QueryRowContext(ctx, `SELECT r.workspace_id::text,r.project_id::text,t.id::text,r.id::text,r.workflow_type,r.created_by::text,r.skill_version_id::text,r.draft_revision::text FROM creation_requests r JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.request_id=r.id AND t.project_id=r.project_id WHERE r.workspace_id=$1 AND r.project_id=$2 AND t.id=$3 AND r.id=$4 AND r.workflow_type=$5`, in.WorkspaceID, in.ProjectID, in.TaskID, in.RequestID, in.WorkflowType).Scan(&out.Identity.WorkspaceID, &out.Identity.ProjectID, &out.Identity.TaskID, &out.Identity.RequestID, &out.Identity.WorkflowType, &out.ActorID, &out.SkillVersionID, &out.Revision)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, e == nil, e
}
