package creationstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) LockTaskWorkSource(ctx context.Context, wid, task string) (creation.TaskWorkSource, error) {
	var out creation.TaskWorkSource
	err := s.tx.QueryRowContext(ctx, `SELECT project_id::text,request_id::text,id::text,kind,variant_key,status FROM creation_video_tasks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, task).Scan(&out.ProjectID, &out.RequestID, &out.TaskID, &out.Kind, &out.VariantKey, &out.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}
