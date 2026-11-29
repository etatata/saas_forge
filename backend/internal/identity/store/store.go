// Package store adapts identity capabilities to SQL. It does not own transactions.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	identity "saasforge.local/backend/internal/identity/facts"
	"time"
)

type Queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type Store struct{ q Queryer }

func New(q Queryer) *Store { return &Store{q: q} }
func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}
func tables(d identity.Domain) (users, sessions, challenges string, err error) {
	switch d {
	case identity.User:
		return "users", "sessions", "auth_tokens", nil
	case identity.Admin:
		return "admin_users", "admin_sessions", "admin_challenges", nil
	default:
		return "", "", "", identity.ErrUnauthenticated
	}
}
func (s *Store) ReadAccount(ctx context.Context, d identity.Domain, field, value string, lock bool) (identity.AccountRecord, error) {
	users, _, _, err := tables(d)
	if err != nil {
		return identity.AccountRecord{}, err
	}
	if field != "id" && field != "email" {
		return identity.AccountRecord{}, identity.ErrInvalid
	}
	tail := "NULL::bytea,-1::bigint,'[]'::jsonb"
	if d == identity.Admin {
		tail = "mfa_ciphertext,last_totp_counter,permissions"
	}
	query := "SELECT id::text,email,password_hash,status,security_version,email_verified_at," + tail + " FROM " + users + " WHERE " + field + "=$1"
	if lock {
		query += " FOR UPDATE"
	}
	var a identity.AccountRecord
	var raw []byte
	err = s.q.QueryRowContext(ctx, query, value).Scan(&a.ID, &a.Email, &a.PasswordHash, &a.Status, &a.SecurityVersion, &a.VerifiedAt, &a.MFACiphertext, &a.TOTPCounter, &raw)
	if err != nil {
		return a, missing(err)
	}
	err = json.Unmarshal(raw, &a.Permissions)
	return a, err
}
func (s *Store) SessionValid(ctx context.Context, d identity.Domain, token, uid string, version int64, now time.Time) (bool, error) {
	return s.sessionValid(ctx, d, token, uid, version, now, false)
}

func (s *Store) SessionValidForShare(ctx context.Context, d identity.Domain, token, uid string, version int64, now time.Time) (bool, error) {
	return s.sessionValid(ctx, d, token, uid, version, now, true)
}

func (s *Store) sessionValid(ctx context.Context, d identity.Domain, token, uid string, version int64, now time.Time, share bool) (bool, error) {
	_, sessions, _, err := tables(d)
	if err != nil {
		return false, err
	}
	var valid bool
	tokenColumn, userColumn := sessionColumns(d)
	query := "SELECT EXISTS(SELECT 1 FROM " + sessions + " WHERE " + tokenColumn + "=$1 AND " + userColumn + "=$2 AND security_version=$3 AND revoked_at IS NULL AND expires_at>$4"
	if share {
		query += " FOR SHARE"
	}
	err = s.q.QueryRowContext(ctx, query+")", token, uid, version, now).Scan(&valid)
	return valid, err
}
func (s *Store) AppendAudit(ctx context.Context, a identity.AuditRecord) error {
	var raw []byte
	var err error
	if a.Details != nil {
		raw, err = json.Marshal(a.Details)
		if err != nil {
			return err
		}
	} else {
		raw = []byte("{}")
	}
	_, err = s.q.ExecContext(ctx, "INSERT INTO identity_audit(id,identity_domain,actor_id,actor_ref,target_id,workspace_id,action,details) VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,''),NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7,$8)", a.ID, a.Domain, a.ActorID, a.ActorRef, a.TargetID, a.WorkspaceID, a.Action, raw)
	return err
}

var _ identity.Store = (*Store)(nil)

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	return err
}
func utcPointer(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
