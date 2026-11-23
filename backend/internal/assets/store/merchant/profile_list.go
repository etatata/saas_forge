package merchant

import (
	"context"
	"strconv"
	"time"

	"dianying.local/backend/internal/identity"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) ProfilePositions(ctx context.Context, wid, collection, kind, query string, after facts.MaterialCursor, limit int) ([]facts.MaterialCursor, error) {
	tables := map[string]string{"profiles": "asset_profiles", "versions": "asset_profile_versions", "snapshots": "asset_project_snapshots", "characters": "asset_characters"}
	table, ok := tables[collection]
	if !ok {
		return nil, identity.ErrInvalid
	}
	sqlText := "SELECT id::text,created_at FROM " + table + " WHERE workspace_id=$1"
	if table == "asset_profile_versions" {
		sqlText += " AND profile_id=$2::uuid"
	} else if table == "asset_project_snapshots" {
		sqlText += " AND project_id=$2::uuid"
	} else {
		sqlText += " AND name ILIKE $2"
	}
	filter := "%" + query + "%"
	if table == "asset_profile_versions" || table == "asset_project_snapshots" {

		filter = query
	}
	args := []any{wid, filter}
	n := 3
	if table == "asset_profiles" {
		sqlText += " AND kind=$3"
		args = append(args, kind)
		n++
	}
	if after.ID != "" {
		sqlText += " AND (created_at,id)<($" + strconv.Itoa(n) + "::timestamptz,$" + strconv.Itoa(n+1) + "::uuid)"
		args = append(args, after.Created, after.ID)
		n += 2
	}
	sqlText += " ORDER BY created_at DESC,id DESC LIMIT $" + strconv.Itoa(n)
	args = append(args, limit)
	rows, err := s.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	positions := []facts.MaterialCursor{}
	for rows.Next() {
		var id string
		var stamp time.Time
		if err := rows.Scan(&id, &stamp); err != nil {
			return nil, err
		}
		positions = append(positions, facts.MaterialCursor{Workspace: wid, ID: id, Created: stamp.UTC().Format(time.RFC3339Nano)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	return positions, nil
}
