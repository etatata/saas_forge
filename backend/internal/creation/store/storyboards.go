package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"errors"
)

func (s *Store) ReadStoryboard(ctx context.Context, wid, uid, key string, byID, lock bool) (creation.StoredStoryboard, error) {
	var out creation.StoredStoryboard
	var revision sql.NullInt64
	column := "project_ref"
	if byID {
		column = "id"
	}
	query := `SELECT id::text,workspace_id::text,project_ref,revision,confirmed,content,project_revision FROM creative_storyboards WHERE workspace_id=$1 AND user_id=$2 AND ` + column + `=$3`
	if lock {
		query += " FOR UPDATE"
	}
	err := s.tx.QueryRowContext(ctx, query, wid, uid, key).Scan(&out.ID, &out.WorkspaceID, &out.ProjectRef, &out.Revision, &out.Confirmed, &out.Content, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	if revision.Valid {
		out.ProjectRevision = &revision.Int64
	}
	return out, err
}
func (s *Store) InsertStoryboard(ctx context.Context, wid, uid string, row creation.StoredStoryboard) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO creative_storyboards(id,workspace_id,user_id,project_ref,revision,content,project_revision) VALUES($1,$2,$3,$4,1,$5,$6) ON CONFLICT DO NOTHING`, row.ID, wid, uid, row.ProjectRef, row.Content, row.ProjectRevision)
	return requireOne(result, err)
}
func (s *Store) UpdateStoryboard(ctx context.Context, wid, uid string, row creation.StoredStoryboard, expected int64) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE creative_storyboards SET revision=$1,content=$2,confirmed=false,project_revision=$3,updated_at=now() WHERE workspace_id=$4 AND user_id=$5 AND id=$6 AND revision=$7`, row.Revision, row.Content, row.ProjectRevision, wid, uid, row.ID, expected)
	return requireOne(result, err)
}
func (s *Store) ConfirmStoredStoryboard(ctx context.Context, wid, uid, id string) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE creative_storyboards SET confirmed=true WHERE workspace_id=$1 AND user_id=$2 AND id=$3 AND confirmed=false`, wid, uid, id)
	return requireOne(result, err)
}
func (s *Store) AppendStoryboardRevision(ctx context.Context, row creation.StoredStoryboard, ignoreExisting bool) error {
	query := `INSERT INTO creative_storyboard_revisions(storyboard_id,revision,content,confirmed,project_revision,created_at) VALUES($1,$2,$3,$4,$5,now())`
	if ignoreExisting {
		query += " ON CONFLICT DO NOTHING"
	}
	_, err := s.tx.ExecContext(ctx, query, row.ID, row.Revision, row.Content, row.Confirmed, row.ProjectRevision)
	return err
}

var _ creation.StoryboardStore = (*Store)(nil)
