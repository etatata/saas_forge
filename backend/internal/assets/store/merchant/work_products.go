package merchant

import (
	"context"

	"dianying.local/backend/internal/assets/facts"
)

// LockWorkProductFacts reads the selections as of the production revision.
// The caller holds the project lock. Product locks serialize concurrent updates
// to the current revision, in the same order for all work in the project.
func (s *Store) LockWorkProductFacts(ctx context.Context, wid, project string, revision int64) ([]facts.WorkProductPair, error) {
	// Use a fresh statement to read the current versions after the locks. The
	// writer might have published another version while this query waited.
	if _, err := s.tx.ExecContext(ctx, `SELECT p.id FROM asset_profiles p
		WHERE p.workspace_id=$1 AND p.kind='product' AND EXISTS (
			SELECT 1 FROM asset_project_snapshots f WHERE f.workspace_id=p.workspace_id
			AND f.project_id=$2 AND f.profile_id=p.id AND f.project_revision <= $3
		)
		ORDER BY p.id FOR SHARE OF p`, wid, project, revision); err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT p.id::text, f.id::text, f.data_snapshot, COALESCE(v.id::text,''), v.data
		FROM asset_profiles p
		JOIN LATERAL (
			SELECT id, data_snapshot FROM asset_project_snapshots
			WHERE workspace_id=p.workspace_id AND project_id=$2 AND profile_id=p.id AND project_revision <= $3
			ORDER BY project_revision DESC LIMIT 1
		) f ON true
		LEFT JOIN asset_profile_versions v ON v.workspace_id=p.workspace_id AND v.profile_id=p.id AND v.revision=p.current_revision
		WHERE p.workspace_id=$1 AND p.kind='product'
		ORDER BY p.id`, wid, project, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pairs []facts.WorkProductPair
	for rows.Next() {
		var pair facts.WorkProductPair
		if err := rows.Scan(&pair.ProfileID, &pair.SnapshotID, &pair.Snapshot, &pair.CurrentVersionID, &pair.Current); err != nil {
			return nil, err
		}
		pairs = append(pairs, pair)
	}
	return pairs, rows.Err()
}
