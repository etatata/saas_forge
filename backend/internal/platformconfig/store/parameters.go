package platformconfigstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/platformconfig"
	"errors"
	"strconv"
	"time"
)

type AdminTransactions interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }
func NewService(auth AdminTransactions, now func() time.Time) (*platformconfig.Service, error) {
	var transactions platformconfig.Transactions
	if auth != nil {
		transactions = func(ctx context.Context, session identity.Session, permission string, fn func(platformconfig.Store, string) error) error {
			return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error { return fn(New(tx), actor) })
		}
	}
	return platformconfig.New(transactions, now)
}

const columns = `parameter_key,version,base_version,state,value,reason,created_by::text,created_at,published_by::text,published_at`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (platformconfig.OperationParameter, error) {
	var out platformconfig.OperationParameter
	var version, base int
	err := row.Scan(&out.Key, &version, &base, &out.State, &out.Value, &out.Reason, &out.CreatedBy, &out.CreatedAt, &out.PublishedBy, &out.PublishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	out.CreatedAt = out.CreatedAt.UTC()
	if out.PublishedAt != nil {
		at := out.PublishedAt.UTC()
		out.PublishedAt = &at
	}
	out.Version, out.BaseVersion = strconv.Itoa(version), strconv.Itoa(base)
	return out, err
}
func (s *Store) AcquireParameterLock(ctx context.Context) error {
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(673440581)`)
	return err
}
func (s *Store) ReadCurrent(ctx context.Context, key string) (platformconfig.OperationParameter, error) {
	return scan(s.tx.QueryRowContext(ctx, `SELECT `+columns+` FROM platform_operation_parameter_versions WHERE parameter_key=$1 AND state='published' ORDER BY version DESC LIMIT 1`, key))
}
func (s *Store) ReadVersion(ctx context.Context, key string, version int, published bool) (platformconfig.OperationParameter, error) {
	query := `SELECT ` + columns + ` FROM platform_operation_parameter_versions WHERE parameter_key=$1 AND version=$2`
	if published {
		query += ` AND state='published'`
	}
	return scan(s.tx.QueryRowContext(ctx, query, key, version))
}
func readRows(rows *sql.Rows) ([]platformconfig.OperationParameter, error) {
	defer rows.Close()
	out := []platformconfig.OperationParameter{}
	for rows.Next() {
		row, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *Store) ReadPublishedParameters(ctx context.Context) ([]platformconfig.OperationParameter, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT ON(parameter_key) `+columns+` FROM platform_operation_parameter_versions WHERE state='published' ORDER BY parameter_key,version DESC`)
	if err != nil {
		return nil, err
	}
	return readRows(rows)
}
func (s *Store) ListVersions(ctx context.Context, key string) ([]platformconfig.OperationParameter, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+columns+` FROM platform_operation_parameter_versions WHERE parameter_key=$1 ORDER BY version DESC LIMIT 100`, key)
	if err != nil {
		return nil, err
	}
	return readRows(rows)
}
func (s *Store) NextVersion(ctx context.Context, key string) (int, error) {
	var next int
	err := s.tx.QueryRowContext(ctx, `SELECT max(version)+1 FROM platform_operation_parameter_versions WHERE parameter_key=$1`, key).Scan(&next)
	return next, err
}
func (s *Store) InsertDraft(ctx context.Context, id string, row platformconfig.OperationParameter) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO platform_operation_parameter_versions(id,parameter_key,version,base_version,state,value,reason,created_by,created_at) VALUES($1,$2,$3,$4,'draft',$5,$6,$7,$8)`, id, row.Key, row.Version, row.BaseVersion, []byte(row.Value), row.Reason, row.CreatedBy, row.CreatedAt)
	return err
}
func (s *Store) PublishVersion(ctx context.Context, key string, version int, actor string, at time.Time) (string, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `UPDATE platform_operation_parameter_versions SET state='published',published_by=$3,published_at=$4 WHERE parameter_key=$1 AND version=$2 RETURNING id::text`, key, version, actor, at).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return id, err
}
func (s *Store) Audit(ctx context.Context, actor, target, action string, details map[string]any) error {
	return identityinfra.AdminAudit(ctx, s.tx, actor, target, action, details)
}

var _ platformconfig.Store = (*Store)(nil)
