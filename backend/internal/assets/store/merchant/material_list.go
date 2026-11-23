package merchant

import (
	"context"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) MaterialPositions(ctx context.Context, wid string, filter facts.AssetFilter, cursor facts.MaterialCursor, limit int) ([]facts.MaterialCursor, error) {
	query := `SELECT u.id::text,u.created_at FROM filevault_uploads u JOIN filevault_versions v ON v.workspace_id=u.workspace_id AND v.id=u.version_id JOIN filevault_files f ON f.workspace_id=v.workspace_id AND f.id=v.file_id
			WHERE u.workspace_id=$1`
	args := []any{wid}
	n := 2
	if filter.Query != "" {
		query += " AND f.name ILIKE $" + strconv.Itoa(n)
		args = append(args, "%"+filter.Query+"%")
		n++
	}
	if filter.FolderID != "" {
		query += " AND EXISTS (SELECT 1 FROM asset_organizations ao WHERE ao.workspace_id=u.workspace_id AND ao.version_id=u.version_id AND ao.folder_id=$" + strconv.Itoa(n) + ")"
		args = append(args, filter.FolderID)
		n++
	}
	if filter.State != "" {
		query += " AND u.state=$" + strconv.Itoa(n)
		args = append(args, filter.State)
		n++
	}
	if filter.ContentType != "" {
		if strings.HasSuffix(filter.ContentType, "/") {
			query += " AND u.content_type LIKE $" + strconv.Itoa(n)
			args = append(args, filter.ContentType+"%")
		} else {
			query += " AND u.content_type=$" + strconv.Itoa(n)
			args = append(args, filter.ContentType)
		}
		n++
	}
	if filter.Tag != "" {
		query += " AND EXISTS (SELECT 1 FROM asset_tags at WHERE at.workspace_id=u.workspace_id AND at.version_id=u.version_id AND at.tag=$" + strconv.Itoa(n) + ")"
		args = append(args, filter.Tag)
		n++
	}
	if filter.Cursor != "" {
		query += " AND (u.created_at,u.id)<($" + strconv.Itoa(n) + "::timestamptz,$" + strconv.Itoa(n+1) + "::uuid)"
		args = append(args, cursor.Created, cursor.ID)
		n += 2
	}
	query += " ORDER BY u.created_at DESC, u.id DESC LIMIT $" + strconv.Itoa(n)
	args = append(args, limit)
	rows, err := s.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]facts.MaterialCursor, 0, limit)
	for rows.Next() {
		var id string
		var created time.Time
		if err := rows.Scan(&id, &created); err != nil {
			return nil, err
		}
		ids = append(ids, facts.MaterialCursor{Workspace: wid, ID: id, Created: created.UTC().Format(time.RFC3339Nano)})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	return ids, nil
}
