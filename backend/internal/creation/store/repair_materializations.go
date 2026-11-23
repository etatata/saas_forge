package creationstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) LockRepairMaterialization(ctx context.Context, wid, repair string) error {
	var id string
	e := s.tx.QueryRowContext(ctx, `SELECT id::text FROM creation_task_repair_origins WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, repair).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return kernel.ErrNotFound
	}
	return e
}
func (s *Store) FindRepairMaterialization(ctx context.Context, wid, repair string) (creation.RepairFrameMaterialization, bool, error) {
	var out creation.RepairFrameMaterialization
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM creation_repair_frame_materializations WHERE workspace_id=$1 AND repair_id=$2`, wid, repair).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	if e != nil {
		return out, false, e
	}
	e = json.Unmarshal(raw, &out)
	if e != nil {
		return out, false, e
	}
	digest, e := creation.ValidateStoryboardContent(out.Content)
	if e != nil || digest != out.Digest {
		return creation.RepairFrameMaterialization{}, false, kernel.ErrConflict
	}
	return out, true, nil
}
func (s *Store) InsertRepairMaterialization(ctx context.Context, m creation.RepairFrameMaterialization) error {
	document, e := json.Marshal(m)
	if e != nil {
		return e
	}
	content, e := json.Marshal(m.Content)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO creation_repair_frame_materializations(workspace_id,repair_id,project_id,task_id,request_id,run_id,source_document_id,source_revision,source_digest,frame_output_id,frame_version_id,frame_sha256,content_digest,content_source,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, m.WorkspaceID, m.RepairID, m.ProjectID, m.TaskID, m.RequestID, m.RunID, m.SourceDocumentID, m.SourceRevision, m.SourceDigest, m.FrameOutputID, m.FrameVersionID, m.FrameSHA256, m.Digest, string(content), document)
	return e
}

var _ creation.RepairFrameMaterializationStore = (*Store)(nil)
