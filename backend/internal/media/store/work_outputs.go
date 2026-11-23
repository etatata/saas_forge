package mediastore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

func (s *Store) FindWorkVersion(ctx context.Context, wid, id string) (media.WorkVersion, bool, error) {
	return scanVersion(s.tx.QueryRowContext(ctx, `SELECT `+versionColumns+versionFrom+` WHERE v.workspace_id=$1 AND v.id=$2`, wid, id))
}
func (s *Store) LockWorkVersion(ctx context.Context, wid, id string) (media.WorkVersion, error) {
	v, found, err := scanVersion(s.tx.QueryRowContext(ctx, `SELECT `+versionColumns+versionFrom+` WHERE v.workspace_id=$1 AND v.id=$2 FOR UPDATE OF v`, wid, id))
	if err == nil && !found {
		err = kernel.ErrNotFound
	}
	return v, err
}
func (s *Store) FindWorkOutput(ctx context.Context, wid, version string) (media.WorkOutput, bool, error) {
	var o media.WorkOutput
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,work_version_id::text,run_id::text,graph_id::text,node_key,job_id::text,result_id::text,cycle,fence,file_id::text,file_version_id::text,file_sha256,byte_size,created_at FROM work_version_outputs WHERE workspace_id=$1 AND work_version_id=$2`, wid, version).Scan(&o.WorkspaceID, &o.WorkVersionID, &o.RunID, &o.GraphID, &o.NodeKey, &o.JobID, &o.ResultID, &o.Cycle, &o.Fence, &o.File.FileID, &o.File.VersionID, &o.File.SHA256, &o.File.ByteSize, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return media.WorkOutput{}, false, nil
	}
	o.File.WorkspaceID = wid
	o.File.Kind = "video"
	o.CreatedAt = o.CreatedAt.UTC()
	return o, err == nil, err
}
func (s *Store) InsertWorkOutput(ctx context.Context, o media.WorkOutput) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_version_outputs(workspace_id,work_version_id,run_id,graph_id,node_key,cycle,job_id,result_id,fence,file_id,file_version_id,file_sha256,byte_size,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, o.WorkspaceID, o.WorkVersionID, o.RunID, o.GraphID, o.NodeKey, o.Cycle, o.JobID, o.ResultID, o.Fence, o.File.FileID, o.File.VersionID, o.File.SHA256, o.File.ByteSize, o.CreatedAt)
	return err
}

var _ media.OutputStore = (*Store)(nil)
