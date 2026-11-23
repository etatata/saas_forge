package merchant

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

func (s *Store) LoadProfileFiles(ctx context.Context, wid, version string) ([]facts.ProfileFile, error) {
	files := make([]facts.ProfileFile, 0)
	rows, err := s.tx.QueryContext(ctx, `SELECT role,file_version_id::text FROM asset_profile_files WHERE workspace_id=$1 AND profile_version_id=$2 ORDER BY position`, wid, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var file facts.ProfileFile
		if err := rows.Scan(&file.Role, &file.FileVersionID); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}
func (s *Store) LoadProfileVersion(ctx context.Context, wid, pid, vid string) (facts.ProfileVersion, error) {
	var out facts.ProfileVersion
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,profile_id::text,revision::text,data,schema_version FROM asset_profile_versions WHERE workspace_id=$1 AND profile_id=$2 AND id=$3`, wid, pid, vid).Scan(&out.ID, &out.ProfileID, &out.Revision, &out.Data, &out.SchemaVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	out.Files, err = s.LoadProfileFiles(ctx, wid, vid)
	return out, err
}
func (s *Store) LoadProfile(ctx context.Context, wid, pid string) (facts.Profile, error) {
	var out facts.Profile
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,kind,name,current_revision::text FROM asset_profiles WHERE workspace_id=$1 AND id=$2`, wid, pid).Scan(&out.ID, &out.WorkspaceID, &out.Kind, &out.Name, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	var vid string
	err = s.tx.QueryRowContext(ctx, `SELECT id::text FROM asset_profile_versions WHERE workspace_id=$1 AND profile_id=$2 AND revision=$3`, wid, pid, out.Revision).Scan(&vid)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	v, err := s.LoadProfileVersion(ctx, wid, pid, vid)
	out.CurrentVersion = &v
	return out, err
}
