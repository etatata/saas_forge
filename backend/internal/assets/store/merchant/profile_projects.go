package merchant

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

func (s *Store) LoadProfileSnapshot(ctx context.Context, wid, id string) (facts.ProfileSnapshot, error) {
	var out facts.ProfileSnapshot
	var revision sql.NullString
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,project_ref,project_revision::text,profile_id::text,profile_version_id::text,data_snapshot FROM asset_project_snapshots WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&out.ID, &out.ProjectRef, &revision, &out.ProfileID, &out.ProfileVersionID, &out.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	out.WorkspaceID = wid
	out.ProjectRevision = revision.String
	out.Files, err = s.LoadProfileFiles(ctx, wid, out.ProfileVersionID)
	return out, err
}
