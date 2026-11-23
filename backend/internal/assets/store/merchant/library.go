package merchant

import (
	"context"

	"dianying.local/backend/internal/filevault"
)

func (s *Store) Decorate(ctx context.Context, upload *filevault.Upload) error {
	rows, err := s.tx.QueryContext(ctx, "SELECT tag FROM asset_tags WHERE workspace_id=$1 AND version_id=$2 ORDER BY tag", upload.WorkspaceID, upload.VersionID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			rows.Close()
			return err
		}
		upload.Tags = append(upload.Tags, tag)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	rows, err = s.tx.QueryContext(ctx, "SELECT purpose FROM asset_purpose_selections WHERE workspace_id=$1 AND version_id=$2 ORDER BY purpose", upload.WorkspaceID, upload.VersionID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var purpose string
		if err := rows.Scan(&purpose); err != nil {
			rows.Close()
			return err
		}
		upload.Purposes = append(upload.Purposes, purpose)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}
