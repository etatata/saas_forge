package store

import (
	"context"
	"database/sql"
	identity "saasforge.local/backend/internal/identity/facts"
	"encoding/json"
	"time"
)

const adminAccountColumns = `a.id::text,a.email,a.status,a.permissions,a.created_at,
 (SELECT max(c.expires_at) FROM admin_challenges c WHERE c.user_id=a.id AND c.purpose='activate_admin' AND c.consumed_at IS NULL AND a.status='pending'),
 (SELECT max(l.occurred_at) FROM identity_audit l WHERE l.identity_domain='admin' AND l.actor_id=a.id AND l.action='login')`

func scanAdminAccount(row interface{ Scan(...any) error }) (identity.AdminAccount, error) {
	var a identity.AdminAccount
	var permissions []byte
	var expires, login sql.NullTime
	if err := row.Scan(&a.ID, &a.Email, &a.Status, &permissions, &a.CreatedAt, &expires, &login); err != nil {
		return a, err
	}
	a.CreatedAt = a.CreatedAt.UTC()
	if expires.Valid {
		t := expires.Time.UTC()
		a.ActivationExpiresAt = &t
	}
	if login.Valid {
		t := login.Time.UTC()
		a.LastLoginAt = &t
	}
	err := json.Unmarshal(permissions, &a.Permissions)
	return a, err
}
func (s *Store) ReadAdminAccount(ctx context.Context, id string) (identity.AdminAccount, error) {
	a, err := scanAdminAccount(s.q.QueryRowContext(ctx, "SELECT "+adminAccountColumns+" FROM admin_users a WHERE a.id::text=$1", id))
	return a, missing(err)
}
func (s *Store) ListAdminAccounts(ctx context.Context, at time.Time, last string, limit int) ([]identity.AdminAccount, error) {
	query := "SELECT " + adminAccountColumns + " FROM admin_users a"
	args := []any{limit}
	if last != "" {
		query += " WHERE (a.created_at,a.id)<($2,$3::uuid)"
		args = append(args, at, last)
	}
	rows, err := s.q.QueryContext(ctx, query+" ORDER BY a.created_at DESC,a.id DESC LIMIT $1", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []identity.AdminAccount{}
	for rows.Next() {
		a, err := scanAdminAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Store) ReadAdminAudit(ctx context.Context, id string) ([]identity.AdminAuditEntry, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT l.id::text,l.action,actor.email,l.target_id::text,l.details,l.occurred_at FROM identity_audit l LEFT JOIN admin_users actor ON actor.id=l.actor_id
 WHERE l.identity_domain='admin' AND (l.target_id=$1 OR l.actor_id=$1) ORDER BY l.occurred_at DESC,l.id DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []identity.AdminAuditEntry{}
	for rows.Next() {
		var e identity.AdminAuditEntry
		var raw []byte
		if err := rows.Scan(&e.ID, &e.Action, &e.ActorEmail, &e.TargetID, &raw, &e.OccurredAt); err != nil {
			return nil, err
		}
		var details struct {
			Reason            string   `json:"reason"`
			TargetDomain      string   `json:"targetDomain"`
			PermissionsBefore []string `json:"permissionsBefore"`
			PermissionsAfter  []string `json:"permissionsAfter"`
		}
		if err := json.Unmarshal(raw, &details); err != nil {
			return nil, err
		}
		e.TargetDomain = details.TargetDomain
		e.Reason = details.Reason
		e.PermissionsBefore = details.PermissionsBefore
		e.PermissionsAfter = details.PermissionsAfter
		e.OccurredAt = e.OccurredAt.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *Store) AdminEmailExists(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admin_users WHERE email=$1)", email).Scan(&exists)
	return exists, err
}
func (s *Store) InsertAdmin(ctx context.Context, a identity.AdminProvisionRecord) error {
	raw, err := json.Marshal(a.Permissions)
	if err != nil {
		return err
	}
	if a.MFACiphertext == nil {
		a.MFACiphertext = []byte{}
	}
	_, err = s.q.ExecContext(ctx, "INSERT INTO admin_users(id,email,password_hash,mfa_ciphertext,permissions,status,activation_required,created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)", a.ID, a.Email, a.PasswordHash, a.MFACiphertext, raw, a.Status, a.ActivationRequired, a.CreatedAt)
	return err
}
func (s *Store) SetAdminPermissions(ctx context.Context, id string, perms []string) error {
	raw, err := json.Marshal(perms)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, "UPDATE admin_users SET permissions=$1 WHERE id=$2", raw, id)
	return err
}
func (s *Store) AdminActivationRequired(ctx context.Context, id string) (bool, error) {
	var pending bool
	err := s.q.QueryRowContext(ctx, "SELECT activation_required FROM admin_users WHERE id=$1", id).Scan(&pending)
	return pending, missing(err)
}
func (s *Store) SetAccountStatus(ctx context.Context, d identity.Domain, id, status string) error {
	users, _, _, err := tables(d)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, "UPDATE "+users+" SET status=$1 WHERE id=$2", status, id)
	return err
}
func (s *Store) SetMFA(ctx context.Context, id string, data []byte, counter int64) error {
	_, err := s.q.ExecContext(ctx, "UPDATE admin_users SET mfa_ciphertext=$1,last_totp_counter=$2 WHERE id=$3", data, counter, id)
	return err
}
func (s *Store) ActivationEmail(ctx context.Context, token string, now time.Time) (string, error) {
	var email string
	err := s.q.QueryRowContext(ctx, "SELECT u.email FROM admin_challenges c JOIN admin_users u ON u.id=c.user_id WHERE c.token_digest=$1 AND c.purpose='activate_admin' AND c.consumed_at IS NULL AND c.expires_at>$2 AND u.status='pending'", token, now).Scan(&email)
	return email, missing(err)
}
func (s *Store) ActivateAdmin(ctx context.Context, id, hash string, now time.Time, counter int64) error {
	_, err := s.q.ExecContext(ctx, "UPDATE admin_users SET password_hash=$1,email_verified_at=$2,last_totp_counter=$3,status='active',activation_required=false WHERE id=$4", hash, now, counter, id)
	return err
}
