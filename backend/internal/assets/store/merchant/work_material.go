package merchant

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

const workMaterialColumns = `m.id::text,m.project_id::text,m.task_id::text,m.work_version_id::text,m.file_id::text,m.file_version_id::text,m.file_sha256,m.created_at`

func scanWorkMaterial(row interface{ Scan(...any) error }) (facts.WorkMaterial, error) {
	var m facts.WorkMaterial
	err := row.Scan(&m.ID, &m.ProjectID, &m.TaskID, &m.WorkVersionID, &m.FileID, &m.FileVersionID, &m.SHA256, &m.CreatedAt)
	m.CreatedAt = m.CreatedAt.UTC()
	return m, err
}

func (s *Store) SaveWorkMaterial(ctx context.Context, wid, actor string, in facts.WorkMaterial) (facts.WorkMaterial, error) {
	out, err := scanWorkMaterial(s.tx.QueryRowContext(ctx, `INSERT INTO asset_work_materials AS m
		(id,workspace_id,project_id,task_id,work_version_id,file_id,file_version_id,file_sha256,created_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(workspace_id,work_version_id) DO NOTHING RETURNING `+workMaterialColumns,
		in.ID, wid, in.ProjectID, in.TaskID, in.WorkVersionID, in.FileID, in.FileVersionID, in.SHA256, actor))
	if errors.Is(err, sql.ErrNoRows) {
		return scanWorkMaterial(s.tx.QueryRowContext(ctx, `SELECT `+workMaterialColumns+` FROM asset_work_materials m WHERE m.workspace_id=$1 AND m.work_version_id=$2`, wid, in.WorkVersionID))
	}
	if err != nil {
		return facts.WorkMaterial{}, err
	}
	_, err = s.AppendAudit(ctx, identity.NewID(), actor, wid, out.ID, "asset_work_material_saved")
	return out, err
}

func (s *Store) ListWorkMaterials(ctx context.Context, wid, after string) (facts.WorkMaterialPage, error) {
	const pageSize = 30
	rows, err := s.tx.QueryContext(ctx, `SELECT `+workMaterialColumns+` FROM asset_work_materials m
		WHERE m.workspace_id=$1 AND ($2='' OR (m.created_at,m.id)<(
			SELECT a.created_at,a.id FROM asset_work_materials a WHERE a.workspace_id=$1 AND a.id=NULLIF($2,'')::uuid))
		ORDER BY m.created_at DESC,m.id DESC LIMIT $3`, wid, after, pageSize+1)
	if err != nil {
		return facts.WorkMaterialPage{}, err
	}
	defer rows.Close()
	out := facts.WorkMaterialPage{Items: []facts.WorkMaterial{}}
	for rows.Next() {
		item, err := scanWorkMaterial(rows)
		if err != nil {
			return facts.WorkMaterialPage{}, err
		}
		if len(out.Items) == pageSize {
			cursor := out.Items[pageSize-1].ID
			out.NextCursor = &cursor
			break
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}
