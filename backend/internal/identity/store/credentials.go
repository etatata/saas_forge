package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
	"time"
)

func (s *Store) IncrementBudget(ctx context.Context, d identity.Domain, key string, now, start time.Time) (int, error) {
	var count int
	err := s.q.QueryRowContext(ctx, `INSERT INTO identity_login_limits(identity_domain,bucket,attempts,started_at) VALUES ($1,$2,1,$3)
 ON CONFLICT(identity_domain,bucket) DO UPDATE SET attempts=CASE WHEN identity_login_limits.started_at<$4 THEN 1 ELSE identity_login_limits.attempts+1 END,
 started_at=CASE WHEN identity_login_limits.started_at<$4 THEN $3 ELSE identity_login_limits.started_at END RETURNING attempts`, d, key, now, start).Scan(&count)
	return count, err
}
func (s *Store) ClearBudget(ctx context.Context, d identity.Domain, account, source string) error {
	if _, err := s.q.ExecContext(ctx, "DELETE FROM identity_login_limits WHERE identity_domain=$1 AND bucket=$2", d, account); err != nil {
		return err
	}
	_, err := s.q.ExecContext(ctx, "UPDATE identity_login_limits SET attempts=GREATEST(attempts-1,0) WHERE identity_domain=$1 AND bucket=$2", d, source)
	return err
}
func (s *Store) SetTOTPCounter(ctx context.Context, uid string, counter int64) error {
	_, err := s.q.ExecContext(ctx, "UPDATE admin_users SET last_totp_counter=$1 WHERE id=$2", counter, uid)
	return err
}
func (s *Store) CreateSession(ctx context.Context, d identity.Domain, token, uid string, version int64, now, expiry time.Time) error {
	_, sessions, _, err := tables(d)
	if err != nil {
		return err
	}
	tokenColumn, userColumn := sessionColumns(d)
	_, err = s.q.ExecContext(ctx, "INSERT INTO "+sessions+"("+tokenColumn+","+userColumn+",security_version,created_at,expires_at) VALUES ($1,$2,$3,$4,$5)", token, uid, version, now, expiry)
	return err
}
func (s *Store) ReadSession(ctx context.Context, d identity.Domain, token string, now time.Time) (identity.SessionRecord, error) {
	_, sessions, _, err := tables(d)
	var r identity.SessionRecord
	if err != nil {
		return r, err
	}
	tokenColumn, userColumn := sessionColumns(d)
	err = s.q.QueryRowContext(ctx, "SELECT "+userColumn+"::text,security_version,expires_at,reauthenticated_at FROM "+sessions+" WHERE "+tokenColumn+"=$1 AND revoked_at IS NULL AND expires_at>$2", token, now).Scan(&r.UserID, &r.SecurityVersion, &r.ExpiresAt, &r.ReauthenticatedAt)
	return r, missing(err)
}
func (s *Store) RevokeSession(ctx context.Context, d identity.Domain, token string, now time.Time) error {
	_, sessions, _, err := tables(d)
	if err != nil {
		return err
	}
	tokenColumn, _ := sessionColumns(d)
	_, err = s.q.ExecContext(ctx, "UPDATE "+sessions+" SET revoked_at=$1 WHERE "+tokenColumn+"=$2 AND revoked_at IS NULL", now, token)
	return err
}
func (s *Store) RevokeUserSessions(ctx context.Context, d identity.Domain, uid string, now time.Time) error {
	_, sessions, _, err := tables(d)
	if err != nil {
		return err
	}
	_, userColumn := sessionColumns(d)
	_, err = s.q.ExecContext(ctx, "UPDATE "+sessions+" SET revoked_at=$1 WHERE "+userColumn+"=$2 AND revoked_at IS NULL", now, uid)
	return err
}
func (s *Store) MarkReauthenticated(ctx context.Context, d identity.Domain, token, uid string, version int64, now time.Time) (bool, error) {
	_, sessions, _, err := tables(d)
	if err != nil {
		return false, err
	}
	tokenColumn, userColumn := sessionColumns(d)
	result, err := s.q.ExecContext(ctx, "UPDATE "+sessions+" SET reauthenticated_at=$1 WHERE "+tokenColumn+"=$2 AND "+userColumn+"=$3 AND security_version=$4 AND revoked_at IS NULL AND expires_at>$1", now, token, uid, version)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
func (s *Store) SessionFresh(ctx context.Context, d identity.Domain, token, uid string, now, since time.Time) (bool, error) {
	users, sessions, _, err := tables(d)
	if err != nil {
		return false, err
	}
	var fresh bool
	tokenColumn, userColumn := sessionColumns(d)
	err = s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+sessions+" s JOIN "+users+" u ON u.id=s."+userColumn+" WHERE s."+tokenColumn+"=$1 AND s."+userColumn+"=$2 AND s.revoked_at IS NULL AND s.expires_at>$3 AND s.reauthenticated_at>$4 AND s.security_version=u.security_version AND u.status='active')", token, uid, now, since).Scan(&fresh)
	return fresh, err
}

func sessionColumns(d identity.Domain) (token, user string) {
	if d == identity.Admin {
		return "token_hash", "admin_user_id"
	}
	return "token_hash", "user_id"
}
func (s *Store) SetPassword(ctx context.Context, d identity.Domain, uid, hash string) error {
	users, _, _, err := tables(d)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, "UPDATE "+users+" SET password_hash=$1 WHERE id=$2", hash, uid)
	return err
}
