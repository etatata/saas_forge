package merchant

import (
	"context"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) ListFolders(ctx context.Context, wid string) ([]facts.MaterialFolder, error) {
	out := []facts.MaterialFolder{}
	rows, err := s.tx.QueryContext(ctx, "SELECT id::text,name,revision FROM asset_folders WHERE workspace_id=$1 ORDER BY name,id", wid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var folder facts.MaterialFolder
		if err := rows.Scan(&folder.ID, &folder.Name, &folder.Revision); err != nil {
			return nil, err
		}
		out = append(out, folder)
	}
	return out, rows.Err()
}
