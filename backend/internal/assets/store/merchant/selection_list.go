package merchant

import "context"

func (s *Store) SelectionIDs(ctx context.Context, wid, id string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT snapshot_id::text FROM asset_project_selections WHERE workspace_id=$1 AND project_id=$2 ORDER BY profile_id`, wid, id)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, sid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	return ids, nil
}
