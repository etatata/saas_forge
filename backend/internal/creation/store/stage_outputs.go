package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"encoding/json"
	"errors"
)

const stageOutputColumns = `id::text,workspace_id::text,project_id::text,task_id::text,request_id::text,run_id::text,job_id::text,attempt_id::text,creator_id::text,kind,item_key,input_digest,digest,content,COALESCE(file_id::text,''),COALESCE(file_version_id::text,''),content_type,byte_size,width,height,duration_ms,created_at`

func (s *Store) FindStageOutput(ctx context.Context, wid, job string) (creation.StageOutput, bool, error) {
	var r creation.StageOutput
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT `+stageOutputColumns+` FROM creation_stage_outputs WHERE workspace_id=$1 AND job_id=$2`, wid, job).Scan(&r.ID, &r.WorkspaceID, &r.ProjectID, &r.TaskID, &r.RequestID, &r.RunID, &r.JobID, &r.AttemptID, &r.CreatorID, &r.Kind, &r.ItemKey, &r.InputDigest, &r.Digest, &raw, &r.FileID, &r.FileVersionID, &r.ContentType, &r.ByteSize, &r.Width, &r.Height, &r.DurationMS, &r.CreatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	if e != nil {
		return r, false, e
	}
	if len(raw) > 0 && string(raw) != "null" {
		r.Content = &creation.StoryboardContent{}
		if e = json.Unmarshal(raw, r.Content); e != nil {
			return r, false, e
		}
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, true, nil
}
func (s *Store) FindPublishedStageOutput(ctx context.Context, wid, result string) (creation.StageOutput, bool, error) {
	var job string
	e := s.tx.QueryRowContext(ctx, `SELECT job_id::text FROM creation_stage_publications WHERE workspace_id=$1 AND result_id=$2`, wid, result).Scan(&job)
	if errors.Is(e, sql.ErrNoRows) {
		return creation.StageOutput{}, false, nil
	}
	if e != nil {
		return creation.StageOutput{}, false, e
	}
	return s.FindStageOutput(ctx, wid, job)
}
func (s *Store) InsertStageOutput(ctx context.Context, r creation.StageOutput) error {
	var raw any
	if r.Content != nil {
		b, e := json.Marshal(r.Content)
		if e != nil {
			return e
		}
		raw = b
	}
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_stage_outputs(id,workspace_id,project_id,task_id,request_id,run_id,job_id,attempt_id,creator_id,kind,item_key,input_digest,digest,content,file_id,file_version_id,content_type,byte_size,width,height,duration_ms,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15,'')::uuid,NULLIF($16,'')::uuid,$17,$18,$19,$20,$21,$22)`, r.ID, r.WorkspaceID, r.ProjectID, r.TaskID, r.RequestID, r.RunID, r.JobID, r.AttemptID, r.CreatorID, r.Kind, r.ItemKey, r.InputDigest, r.Digest, raw, r.FileID, r.FileVersionID, r.ContentType, r.ByteSize, r.Width, r.Height, r.DurationMS, r.CreatedAt)
	return e
}
func (s *Store) FindStagePublication(ctx context.Context, wid, job string) (string, bool, error) {
	var result string
	e := s.tx.QueryRowContext(ctx, `SELECT result_id::text FROM creation_stage_publications WHERE workspace_id=$1 AND job_id=$2`, wid, job).Scan(&result)
	if errors.Is(e, sql.ErrNoRows) {
		return "", false, nil
	}
	return result, e == nil, e
}
func (s *Store) InsertStagePublication(ctx context.Context, r creation.StageOutput, result string) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_stage_publications(workspace_id,run_id,job_id,output_id,result_id) VALUES($1,$2,$3,$4,$5)`, r.WorkspaceID, r.RunID, r.JobID, r.ID, result)
	return e
}

var _ creation.StageOutputStore = (*Store)(nil)
