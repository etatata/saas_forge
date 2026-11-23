package merchant

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/filevault"
)

func (s *Store) AssetUploadMetadata(ctx context.Context, wid, vid string, out *filevault.Upload) error {
	var revision string
	var folder sql.NullString
	err := s.tx.QueryRowContext(ctx, "SELECT revision::text,folder_id::text FROM asset_organizations WHERE workspace_id=$1 AND version_id=$2", wid, vid).Scan(&revision, &folder)
	if err == sql.ErrNoRows {
		out.OrganizationRevision = "0"
		return nil
	}
	if err != nil {
		return err
	}
	out.OrganizationRevision = revision
	if folder.Valid {
		out.FolderID = &folder.String
	}
	return nil
}
