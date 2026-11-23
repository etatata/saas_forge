package store

import (
	"context"
	"database/sql"
	"errors"
)

// HasAdminPermission reads an additional permission inside the caller's already
// authorized transaction. It does not authenticate a session or acquire locks.
func (s *Store) HasAdminPermission(ctx context.Context, actor, permission string) (bool, error) {
	var allowed bool
	err := s.q.QueryRowContext(ctx, `SELECT permissions ? $2 FROM admin_users WHERE id=$1`, actor, permission).Scan(&allowed)
	return allowed, err
}

// ReadAdminPublicEmail exposes only the publisher label, without credentials or
// permissions. A missing publisher remains an absent label in historic records.
func (s *Store) ReadAdminPublicEmail(ctx context.Context, actor string) (*string, error) {
	var email string
	err := s.q.QueryRowContext(ctx, `SELECT email FROM admin_users WHERE id=$1`, actor).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &email, nil
}

func (s *Store) LockAdminShared(ctx context.Context, uid string) error {
	_, err := s.q.ExecContext(ctx, "SELECT id FROM admin_users WHERE id=$1 FOR SHARE", uid)
	return err
}
func (s *Store) LockAdminManagers(ctx context.Context, ids []string) error {
	if ids == nil {
		ids = []string{}
	}
	rows, err := s.q.QueryContext(ctx, `SELECT id FROM admin_users WHERE id::text=ANY($1::text[]) OR permissions @> '["admin.manage"]'::jsonb ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func (s *Store) LockMerchantAccounts(ctx context.Context, ids []string) ([]string, error) {
	rows, err := s.q.QueryContext(ctx, "SELECT id::text FROM merchant_users WHERE id::text=ANY($1::text[]) ORDER BY id FOR UPDATE", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
func (s *Store) AdminManagerCount(ctx context.Context, excluding []string) (int, error) {
	var n int
	err := s.q.QueryRowContext(ctx, `SELECT count(*) FROM admin_users WHERE status='active' AND email_verified_at IS NOT NULL AND permissions @> '["admin.manage"]'::jsonb AND NOT (id::text=ANY($1::text[]))`, excluding).Scan(&n)
	return n, err
}
