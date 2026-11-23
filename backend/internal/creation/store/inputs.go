package creationstore

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
)

// References 的回调都绑定在调用方已授权的同一事务；不返回 SQL 类型。
type References struct {
	DocumentAccess       func(context.Context, identity.Session, string, string, creation.StoryboardContent) error
	DocumentDependencies func(context.Context, identity.Session, string, string, creation.StoryboardContent, bool) error
	Skill                func(context.Context, string) (catalog.DraftSkill, error)
	Skills               func(context.Context) ([]catalog.DraftSkill, error)
	Mention              func(context.Context, string, string, string, string) (string, bool, error)
}

// ReferenceQueries 仅用于装配既有领域的过渡查询，不进入领域端口。
type ReferenceQueries struct {
	DocumentAccess       func(context.Context, *sql.Tx, identity.Session, string, string, creation.StoryboardContent) error
	DocumentDependencies func(context.Context, *sql.Tx, identity.Session, string, string, creation.StoryboardContent, bool) error
	Skill                func(context.Context, *sql.Tx, string) (catalog.DraftSkill, error)
	Skills               func(context.Context, *sql.Tx) ([]catalog.DraftSkill, error)
	Mention              func(context.Context, *sql.Tx, string, string, string, string) (string, bool, error)
}

func (q ReferenceQueries) Bind(tx *sql.Tx) References {
	var refs References
	if q.DocumentAccess != nil {
		refs.DocumentAccess = func(ctx context.Context, session identity.Session, wid, project string, c creation.StoryboardContent) error {
			return q.DocumentAccess(ctx, tx, session, wid, project, c)
		}
	}
	if q.DocumentDependencies != nil {
		refs.DocumentDependencies = func(ctx context.Context, session identity.Session, wid, project string, c creation.StoryboardContent, confirm bool) error {
			return q.DocumentDependencies(ctx, tx, session, wid, project, c, confirm)
		}
	}
	if q.Skill != nil {
		refs.Skill = func(ctx context.Context, id string) (catalog.DraftSkill, error) { return q.Skill(ctx, tx, id) }
	}
	if q.Skills != nil {
		refs.Skills = func(ctx context.Context) ([]catalog.DraftSkill, error) { return q.Skills(ctx, tx) }
	}
	if q.Mention != nil {
		refs.Mention = func(ctx context.Context, wid, kind, id, version string) (string, bool, error) {
			return q.Mention(ctx, tx, wid, kind, id, version)
		}
	}
	return refs
}
func InputPorts(auth ProjectTransactions, queries ReferenceQueries) creation.InputPorts {
	if auth == nil {
		return creation.InputPorts{}
	}
	return creation.InputPorts{Within: func(ctx context.Context, session identity.Session, wid string, fn func(creation.InputStore) error) error {
		return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(New(tx, queries.Bind(tx))) })
	}}
}
func (s *Store) ReadInput(ctx context.Context, wid, uid, id string, lock bool) (creation.StoredInput, error) {
	out := creation.StoredInput{Metadata: creation.InputDraftMetadata{ID: id, WorkspaceID: wid, IdentityDomain: "merchant"}}
	query := `SELECT d.mode,d.revision::text,d.schema_version,d.updated_at,d.content,b.body_ciphertext FROM creative_drafts d LEFT JOIN creative_draft_bodies b USING(workspace_id,user_id,id) WHERE d.workspace_id=$1 AND d.user_id=$2 AND d.id=$3`
	if lock {
		query += " FOR UPDATE OF d"
	}
	err := s.tx.QueryRowContext(ctx, query, wid, uid, id).Scan(&out.Metadata.Mode, &out.Metadata.Revision, &out.Metadata.SchemaVersion, &out.Metadata.UpdatedAt, &out.LegacyContent, &out.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return out, identity.ErrNotFound
	}
	out.Metadata.UpdatedAt = out.Metadata.UpdatedAt.UTC()
	return out, err
}
func (s *Store) WriteInput(ctx context.Context, wid, uid, id, mode string, current int64, at time.Time, encrypted []byte) error {
	var result sql.Result
	var err error
	if current == 0 {
		result, err = s.tx.ExecContext(ctx, `INSERT INTO creative_drafts(workspace_id,user_id,id,mode,content,revision,updated_at,schema_version) VALUES($1,$2,$3,$4,'{"privateBody":true}',1,$5,1) ON CONFLICT DO NOTHING`, wid, uid, id, mode, at)
	} else {
		result, err = s.tx.ExecContext(ctx, `UPDATE creative_drafts SET mode=$1,revision=$2,updated_at=$3 WHERE workspace_id=$4 AND user_id=$5 AND id=$6 AND revision=$7`, mode, current+1, at, wid, uid, id, current)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return identity.ErrConflict
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO creative_draft_bodies(workspace_id,user_id,id,body_ciphertext) VALUES($1,$2,$3,$4) ON CONFLICT(workspace_id,user_id,id) DO UPDATE SET body_ciphertext=EXCLUDED.body_ciphertext`, wid, uid, id, encrypted)
	return err
}
func (s *Store) ListInputMetadata(ctx context.Context, wid, uid string, after *creation.InputPosition, limit int) ([]creation.InputDraftMetadata, error) {
	query := `SELECT id,mode,revision::text,schema_version,updated_at FROM creative_drafts WHERE workspace_id=$1 AND user_id=$2`
	args := []any{wid, uid}
	if after != nil {
		query += ` AND (updated_at,id)<($3,$4)`
		args = append(args, after.UpdatedAt, after.ID)
	}
	args = append(args, limit)
	query += ` ORDER BY updated_at DESC,id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []creation.InputDraftMetadata{}
	for rows.Next() {
		item := creation.InputDraftMetadata{WorkspaceID: wid, IdentityDomain: "merchant"}
		if err := rows.Scan(&item.ID, &item.Mode, &item.Revision, &item.SchemaVersion, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.UpdatedAt = item.UpdatedAt.UTC()
		out = append(out, item)
	}
	return out, rows.Err()
}
func (s *Store) ReadSkill(ctx context.Context, id string) (catalog.DraftSkill, error) {
	if s.refs.Skill == nil {
		return catalog.DraftSkill{}, creation.ErrUnavailable
	}
	return s.refs.Skill(ctx, id)
}
func (s *Store) ReadSkills(ctx context.Context) ([]catalog.DraftSkill, error) {
	if s.refs.Skills == nil {
		return nil, creation.ErrUnavailable
	}
	return s.refs.Skills(ctx)
}
func (s *Store) ReadMention(ctx context.Context, wid string, in creation.InputMention) (string, bool, error) {
	if s.refs.Mention == nil {
		return "", false, creation.ErrUnavailable
	}
	return s.refs.Mention(ctx, wid, in.Kind, in.ID, in.VersionID)
}
func (s *Store) ReadAttachment(ctx context.Context, wid, id string) (creation.InputFileFact, error) {
	out, err := filevaultstore.New(s.tx).InputMetadata(ctx, wid, id)
	return creation.InputFileFact{VersionID: out.VersionID, Name: out.Name, State: out.State}, err
}

var _ creation.InputStore = (*Store)(nil)
var _ creation.AdmissionStore = (*Store)(nil)
