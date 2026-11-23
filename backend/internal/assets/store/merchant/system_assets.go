package merchant

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) ProjectSystemRefs(ctx context.Context, wid, project string) ([]facts.SystemRef, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT asset_id::text,version_id::text,purpose FROM project_system_asset_refs WHERE workspace_id=$1 AND project_id=$2 ORDER BY asset_id,purpose`, wid, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SystemRef{}
	for rows.Next() {
		var r facts.SystemRef
		if err := rows.Scan(&r.AssetID, &r.VersionID, &r.Purpose); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func scanSystemAsset(row interface{ Scan(...any) error }, extra ...any) (facts.SystemAsset, error) {
	var a facts.SystemAsset
	var media, purposes []byte
	if err := row.Scan(append([]any{&a.ID, &a.Name, &a.Kind, &a.ContentType, &media, &a.Previewable, &purposes}, extra...)...); err != nil {
		return a, err
	}
	if err := json.Unmarshal(media, &a.Media); err != nil {
		return a, err
	}
	return a, json.Unmarshal(purposes, &a.GenerationPurposes)
}
