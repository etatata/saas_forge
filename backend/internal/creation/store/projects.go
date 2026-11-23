package creationstore

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
)

type ProjectTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}

func NewService(auth ProjectTransactions, now func() time.Time, queries ...ReferenceQueries) *creation.Service {
	var transactions creation.Transactions
	var documents creation.DocumentTransactions
	if auth != nil {
		transactions = func(ctx context.Context, session identity.Session, wid string, fn func(creation.StoryboardStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
				var refs References
				if len(queries) > 0 {
					refs = queries[0].Bind(tx)
				}
				return fn(New(tx, refs))
			})
		}
		documents = func(ctx context.Context, session identity.Session, wid string, fn func(creation.DocumentStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
				var refs References
				if len(queries) > 0 {
					refs = queries[0].Bind(tx)
				}
				return fn(New(tx, refs))
			})
		}
	}
	return creation.New(transactions, now).WithDocumentTransactions(documents)
}
func (s *Store) ReadProject(ctx context.Context, wid, id string, lock bool) (creation.ProjectFact, error) {
	query := `SELECT name,revision FROM projects WHERE workspace_id=$1 AND id=$2`
	if lock {
		query += " FOR UPDATE"
	}
	var out creation.ProjectFact
	err := s.tx.QueryRowContext(ctx, query, wid, id).Scan(&out.Name, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) FindProjectReceipt(ctx context.Context, wid, uid, key string) (creation.ProjectReceipt, bool, error) {
	var out creation.ProjectReceipt
	err := s.tx.QueryRowContext(ctx, `SELECT name,project_id::text FROM asset_project_create_receipts WHERE workspace_id=$1 AND user_id=$2 AND business_key=$3`, wid, uid, key).Scan(&out.Name, &out.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) InsertProject(ctx context.Context, wid, uid, id, name, key string) error {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO projects(id,workspace_id,name) VALUES($1,$2,$3)`, id, wid, name); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO asset_project_create_receipts(workspace_id,user_id,business_key,name,project_id) VALUES($1,$2,$3,$4,$5)`, wid, uid, key, name, id)
	return err
}
func (s *Store) AdvanceProject(ctx context.Context, wid, id string, revision int64) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE projects SET revision=$1 WHERE workspace_id=$2 AND id=$3 AND revision=$4`, revision+1, wid, id, revision)
	return requireOne(result, err)
}
func (s *Store) HasStaleStoryboard(ctx context.Context, wid, project string, revision int64) (bool, error) {
	var out bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creative_storyboards WHERE workspace_id=$1 AND project_ref=$2 AND project_revision IS DISTINCT FROM $3)`, wid, project, revision).Scan(&out)
	return out, err
}
func (s *Store) ListProjects(ctx context.Context, wid, query string, after *creation.ProjectPosition, limit int) ([]creation.ProjectPosition, error) {
	sqlText := `SELECT id::text,created_at FROM projects WHERE workspace_id=$1 AND name ILIKE $2`
	args := []any{wid, "%" + query + "%"}
	if after != nil {
		sqlText += ` AND (created_at,id)<($3::timestamptz,$4::uuid)`
		args = append(args, after.CreatedAt, after.ID)
	}
	args = append(args, limit)
	sqlText += ` ORDER BY created_at DESC,id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := s.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []creation.ProjectPosition{}
	for rows.Next() {
		var row creation.ProjectPosition
		if err := rows.Scan(&row.ID, &row.CreatedAt); err != nil {
			return nil, err
		}
		row.CreatedAt = row.CreatedAt.UTC()
		out = append(out, row)
	}
	return out, rows.Err()
}
func requireOne(result sql.Result, err error) error {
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
	return nil
}

// ProjectBridge binds creation use cases to the caller's authorized transaction.
type ProjectBridge struct {
	service *creation.Service
	store   *Store
}

func Projects(tx *sql.Tx, service *creation.Service) *ProjectBridge {
	return &ProjectBridge{service: service, store: New(tx, References{})}
}
func (b *ProjectBridge) LoadProject(ctx context.Context, wid, id string, lock bool) (string, int64, error) {
	return b.service.LoadProject(ctx, b.store, wid, id, lock)
}
func (b *ProjectBridge) CreateProject(ctx context.Context, wid, uid, name, key string) (string, bool, error) {
	return b.service.CreateProject(ctx, b.store, wid, uid, name, key)
}
func (b *ProjectBridge) StaleStoryboard(ctx context.Context, wid, id string, revision int64) (bool, error) {
	return b.service.StaleStoryboard(ctx, b.store, wid, id, revision)
}
func (b *ProjectBridge) ListProjectIDs(ctx context.Context, wid, query, cursor string, limit int) ([]string, *string, error) {
	return b.service.ListProjectIDs(ctx, b.store, wid, query, cursor, limit)
}
func (b *ProjectBridge) AdoptProject(ctx context.Context, wid, id string, save func(int64) (bool, error)) error {
	return b.service.AdoptProject(ctx, b.store, wid, id, save)
}
