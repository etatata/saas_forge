package mediastore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/media"
	"encoding/json"
	"errors"
)

func (s *Store) FindCompositionBinding(ctx context.Context, wid, version string) (media.CompositionBinding, bool, error) {
	var b media.CompositionBinding
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,work_version_id::text,logical_input_digest,materialized_input_digest,spec_digest,manifest,created_at FROM media_composition_bindings WHERE workspace_id=$1 AND work_version_id=$2`, wid, version).Scan(&b.WorkspaceID, &b.WorkVersionID, &b.LogicalInputDigest, &b.MaterializedInputDigest, &b.SpecDigest, &raw, &b.CreatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return b, false, nil
	}
	if e != nil {
		return b, false, e
	}
	var manifest media.CompositionManifest
	if e = json.Unmarshal(raw, &manifest); e != nil {
		return b, false, e
	}
	b.Manifest, e = json.Marshal(manifest)
	b.CreatedAt = b.CreatedAt.UTC()
	return b, e == nil, e
}
func (s *Store) InsertCompositionBinding(ctx context.Context, b media.CompositionBinding) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO media_composition_bindings(workspace_id,work_version_id,logical_input_digest,materialized_input_digest,spec_digest,manifest,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, b.WorkspaceID, b.WorkVersionID, b.LogicalInputDigest, b.MaterializedInputDigest, b.SpecDigest, []byte(b.Manifest), b.CreatedAt)
	return e
}

var _ media.CompositionBindingStore = (*Store)(nil)
