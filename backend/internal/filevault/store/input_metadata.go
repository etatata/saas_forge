package filevaultstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
)

func (s *Store) InputMetadata(ctx context.Context, wid, id string) (filevault.Upload, error) {
	var out filevault.Upload
	var contentType string
	var hash, failure, media sql.NullString
	var size sql.NullInt64
	err := s.tx.QueryRowContext(ctx, `SELECT u.id::text,u.workspace_id::text,u.file_id::text,u.version_id::text,u.state,u.expires_at,u.content_type,u.failure_code,v.sha256,v.byte_size,v.media,f.name
	FROM upload_sessions u JOIN file_versions v ON v.workspace_id=u.workspace_id AND v.id=u.version_id JOIN files f ON f.workspace_id=u.workspace_id AND f.id=u.file_id
WHERE u.id::text=$1 AND u.workspace_id::text=$2`, id, wid).Scan(&out.ID, &out.WorkspaceID, &out.FileID, &out.VersionID, &out.State, &out.ExpiresAt, &contentType, &failure, &hash, &size, &media, &out.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if failure.Valid {
		out.FailureCode = &failure.String
	}
	if hash.Valid {
		out.SHA256 = &hash.String
	}
	if size.Valid {
		out.ByteSize = &size.Int64
	}
	if media.Valid {
		if err := json.Unmarshal([]byte(media.String), &out.Media); err != nil {
			return out, err
		}
	}
	return out, nil
}
