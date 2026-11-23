package merchant

import (
	"context"
	"strconv"

	"dianying.local/backend/internal/assets/facts"
)

const systemAssetColumns = `a.id::text,a.name,a.kind,f.content_type,f.media,a.previewable,to_jsonb(a.generation_purposes)`

func (s *Store) SystemAssetPositions(ctx context.Context, kind, query string, after facts.MaterialCursor, limit int) ([]facts.SystemAssetPosition, error) {
	text := `SELECT ` + systemAssetColumns + `,a.created_at FROM system_assets a JOIN filevault_platform_files f ON f.id=a.file_id WHERE a.status='active' AND a.listed AND a.browsable`
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	if kind != "" {
		text += " AND a.kind=" + arg(kind)
	}
	if query != "" {
		text += " AND strpos(lower(a.name),lower(" + arg(query) + "))>0"
	}
	if after.ID != "" {
		text += " AND (a.created_at,a.id)<(" + arg(after.Created) + "::timestamptz," + arg(after.ID) + "::uuid)"
	}
	text += " ORDER BY a.created_at DESC,a.id DESC LIMIT " + arg(limit)
	rows, err := s.tx.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SystemAssetPosition{}
	for rows.Next() {
		var row facts.SystemAssetPosition
		row.Asset, err = scanSystemAsset(rows, &row.Created)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *Store) ProjectSystemAssets(ctx context.Context, wid, project string) ([]facts.ProjectSystemAsset, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT r.asset_id::text,r.version_id::text,r.file_id::text,r.purpose,r.created_by::text,r.created_at,v.name,v.kind FROM project_system_asset_refs r JOIN system_asset_versions v ON v.id=r.version_id WHERE r.workspace_id=$1 AND r.project_id=$2 ORDER BY r.created_at,r.asset_id`, wid, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.ProjectSystemAsset{}
	for rows.Next() {
		item := facts.ProjectSystemAsset{SystemAssetReference: facts.SystemAssetReference{ProjectID: project}, Alternatives: []facts.SystemAsset{}}
		if err := rows.Scan(&item.AssetID, &item.VersionID, &item.FileID, &item.Purpose, &item.SelectedBy, &item.SelectedAt, &item.Name, &item.Kind); err != nil {
			return nil, err
		}
		item.SelectedAt = item.SelectedAt.UTC()
		out = append(out, item)
	}
	return out, rows.Err()
}
func (s *Store) SystemAlternatives(ctx context.Context, kind, purpose, id string) ([]facts.SystemAsset, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+systemAssetColumns+` FROM system_assets a JOIN filevault_platform_files f ON f.id=a.file_id WHERE a.status='active' AND a.listed AND a.browsable AND a.kind=$1 AND $2=ANY(a.generation_purposes) AND a.id<>$3 ORDER BY a.created_at DESC,a.id DESC LIMIT 5`, kind, purpose, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SystemAsset{}
	for rows.Next() {
		row, err := scanSystemAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
