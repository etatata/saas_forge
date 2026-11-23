package creationstore

import (
	"context"

	"dianying.local/backend/internal/creation"
)

func (s *Store) ReadCostTaskMetadata(ctx context.Context, wid string, ids []string) ([]creation.CostTaskMetadata, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text,request_id::text,kind FROM creation_video_tasks WHERE workspace_id=$1 AND id=ANY($2::uuid[]) ORDER BY id`, wid, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []creation.CostTaskMetadata{}
	for rows.Next() {
		var item creation.CostTaskMetadata
		if err := rows.Scan(&item.ID, &item.RequestID, &item.Kind); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

var _ creation.CostTaskQueries = (*Store)(nil)
