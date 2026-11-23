// Package creationstore adapts creation ports to the caller's existing SQL tx.
package creationstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type Store struct {
	tx   *sql.Tx
	refs References
}

func New(tx *sql.Tx, refs References) *Store { return &Store{tx: tx, refs: refs} }
func (s *Store) FindAdmission(ctx context.Context, wid, uid, key string) (creation.AdmissionReceipt, bool, error) {
	var out creation.AdmissionReceipt
	err := s.tx.QueryRowContext(ctx, `SELECT r.id::text,t.id::text,r.project_id::text,r.project_revision::text,t.kind,t.status,r.created_at,r.draft_id,r.draft_revision::text,r.kind FROM creation_requests r JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.request_id=r.id AND t.parent_task_id IS NULL WHERE r.workspace_id=$1 AND r.created_by=$2 AND r.business_key=$3 AND r.admission_version=1`, wid, uid, key).Scan(&out.Result.RequestID, &out.Result.VideoTaskID, &out.Result.ProjectRef, &out.Result.ProjectRevision, &out.Result.Kind, &out.Result.Status, &out.Result.CreatedAt, &out.DraftID, &out.Revision, &out.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.Result.WorkspaceID = wid
	out.Result.CreatedAt = out.Result.CreatedAt.UTC()
	return out, true, nil
}
func (s *Store) LockProject(ctx context.Context, wid, project string) (int64, error) {
	var revision int64
	err := s.tx.QueryRowContext(ctx, `SELECT revision FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, project).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, identity.ErrNotFound
	}
	return revision, err
}
func (s *Store) RequireUnrestricted(ctx context.Context, wid string) error {
	return workspace.RequireUnrestricted(ctx, workspacestore.New(s.tx), wid)
}
func (s *Store) InsertAdmission(ctx context.Context, wid string, record creation.AdmissionRecord) (bool, error) {
	out := record.Result
	result, err := s.tx.ExecContext(ctx, `INSERT INTO creation_requests(id,workspace_id,project_id,created_by,business_key,kind,draft_id,draft_revision,project_revision,skill_id,skill_version_id,workflow_type,created_at,admission_version,skill_version_state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,1,'published') ON CONFLICT(workspace_id,created_by,business_key) DO NOTHING`, out.RequestID, wid, out.ProjectRef, record.ActorID, record.Key, record.Kind, record.DraftID, record.DraftRevision, out.ProjectRevision, record.SkillID, record.SkillVersionID, record.Workflow, out.CreatedAt)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO creation_request_bodies(workspace_id,request_id,created_by,body_ciphertext) VALUES($1,$2,$3,$4)`, wid, out.RequestID, record.ActorID, record.Ciphertext); err != nil {
		return false, err
	}
	variant := "single"
	if record.Kind == "batch" {
		variant = ""
	}
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO creation_video_tasks(id,workspace_id,project_id,request_id,request_kind,kind,variant_key,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`, out.VideoTaskID, wid, out.ProjectRef, out.RequestID, record.Kind, out.Kind, variant, out.CreatedAt); err != nil {
		return false, err
	}
	if err := s.appendEvent(ctx, wid, out.VideoTaskID, "admitted", json.RawMessage(`{}`), out.CreatedAt); err != nil {
		return false, err
	}
	return true, nil
}
func (s *Store) ReadRequestInput(ctx context.Context, wid, id, uid string) (creation.FrozenRequestInput, bool, error) {
	var out creation.FrozenRequestInput
	err := s.tx.QueryRowContext(ctx, `SELECT r.draft_revision::text,b.body_ciphertext FROM creation_requests r JOIN creation_request_bodies b ON b.workspace_id=r.workspace_id AND b.request_id=r.id WHERE r.workspace_id=$1 AND r.id=$2 AND r.created_by=$3`, wid, id, uid).Scan(&out.Revision, &out.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
