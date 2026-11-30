package infra

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/identity"
)

func (s adminAuthStore) InvalidateChallenges(ctx context.Context, d identity.Domain, id, purpose string, now time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, `UPDATE admin_auth_challenges SET consumed_at=$3 WHERE admin_user_id=$1 AND ($2='' OR purpose=$2) AND consumed_at IS NULL`, id, purpose, now)
	return err
}
func (s adminAuthStore) InsertChallenge(ctx context.Context, d identity.Domain, c identity.ChallengeRecord) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, `INSERT INTO admin_auth_challenges(token_hash,admin_user_id,purpose,security_version,created_at,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6)`, c.TokenDigest, c.UserID, c.Purpose, c.SecurityVersion, c.CreatedAt, c.ExpiresAt)
	return err
}
func (s adminAuthStore) FindChallenge(ctx context.Context, d identity.Domain, token, purpose string, now time.Time, lock bool) (identity.ChallengeRecord, error) {
	c := identity.ChallengeRecord{TokenDigest: token, Purpose: purpose}
	if d != identity.Admin {
		return c, identity.ErrUnauthenticated
	}
	query := `SELECT admin_user_id::text,security_version,created_at,expires_at FROM admin_auth_challenges WHERE token_hash=$1 AND purpose=$2
 AND consumed_at IS NULL AND expires_at>$3 AND delivered_at IS NOT NULL AND NOT delivery_failed`
	if lock {
		query += " FOR UPDATE"
	}
	err := s.db.QueryRow(ctx, query, token, purpose, now).Scan(&c.UserID, &c.SecurityVersion, &c.CreatedAt, &c.ExpiresAt)
	return c, adminAuthRecord(err)
}
func (s adminAuthStore) ConsumeChallenge(ctx context.Context, d identity.Domain, token string, now time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, "UPDATE admin_auth_challenges SET consumed_at=$2 WHERE token_hash=$1", token, now)
	return err
}
func (s adminAuthStore) VerifyEmail(ctx context.Context, d identity.Domain, id string, now time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, "UPDATE admin_users SET email_verified_at=$2 WHERE id=$1", id, now)
	return err
}
func (s adminAuthStore) ActivationEmail(ctx context.Context, token string, now time.Time) (string, error) {
	var email string
	err := s.db.QueryRow(ctx, `SELECT a.email FROM admin_auth_challenges c JOIN admin_users a ON a.id=c.admin_user_id
 WHERE c.token_hash=$1 AND c.purpose='activate_admin' AND c.consumed_at IS NULL AND c.expires_at>$2 AND a.enabled AND a.activation_required`, token, now).Scan(&email)
	return email, adminAuthRecord(err)
}
func (s adminAuthStore) ActivateAdmin(ctx context.Context, id, hash string, now time.Time, counter int64) error {
	_, err := s.db.Exec(ctx, "UPDATE admin_users SET password_hash=$2,email_verified_at=$3,last_totp_counter=$4,activation_required=false WHERE id=$1", id, hash, now, counter)
	return err
}
func (s adminAuthStore) EnqueueMail(ctx context.Context, m identity.MailRecord) error {
	if m.Domain != identity.Admin || m.InvitationID != "" {
		return identity.ErrInvalid
	}
	_, err := s.db.Exec(ctx, `INSERT INTO admin_auth_mail(id,token_hash,encrypted_message,next_attempt_at,created_at,expires_at) VALUES ($1,$2,$3,$4,$4,$5)`, m.ID, m.TokenDigest, m.EncryptedMessage, m.CreatedAt, m.ExpiresAt)
	return err
}
func (s adminAuthStore) ExpireMail(ctx context.Context, now time.Time, limit int) error {
	_, err := s.db.Exec(ctx, `UPDATE admin_auth_mail SET state='failed', encrypted_message=''::bytea
 WHERE state IN ('pending','sending') AND (lease_until IS NULL OR lease_until<=$1) AND (expires_at<=$1 OR attempts>=$2)`, now, limit)
	return err
}
func (s adminAuthStore) ClaimMail(ctx context.Context, now time.Time, owner string, until time.Time, limit int) (identity.MailJob, bool, error) {
	j := identity.MailJob{Domain: identity.Admin, Owner: owner, Kind: "account_challenge"}
	err := s.db.QueryRow(ctx, `SELECT m.id::text,c.admin_user_id::text,m.token_hash,m.encrypted_message,m.attempts
 FROM admin_auth_mail m JOIN admin_auth_challenges c ON c.token_hash=m.token_hash
 WHERE ((m.state='pending' AND m.next_attempt_at<=$1) OR (m.state='sending' AND m.lease_until<=$1))
 AND m.expires_at>$1 AND m.attempts<$2 ORDER BY m.created_at,m.id FOR UPDATE OF m SKIP LOCKED LIMIT 1`, now, limit).Scan(&j.ID, &j.UserID, &j.TokenDigest, &j.Data, &j.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.MailJob{}, false, nil
	}
	if err != nil {
		return j, false, err
	}
	_, err = s.db.Exec(ctx, `UPDATE admin_auth_mail SET state='sending',lease_owner=$2,lease_until=$3,attempts=attempts+1 WHERE id=$1`, j.ID, owner, until)
	return j, err == nil, err
}
func (s adminAuthStore) ReadChallengeDelivery(ctx context.Context, d identity.Domain, token, id string, now time.Time) (identity.ChallengeDeliveryRecord, error) {
	var c identity.ChallengeDeliveryRecord
	if d != identity.Admin {
		return c, identity.ErrUnauthenticated
	}
	err := s.db.QueryRow(ctx, `SELECT `+adminAccountState+`,c.purpose,c.security_version,a.security_version
 FROM admin_auth_challenges c JOIN admin_users a ON a.id=c.admin_user_id WHERE c.token_hash=$1 AND a.id=$2 AND c.consumed_at IS NULL AND c.expires_at>$3`, token, id, now).Scan(&c.Status, &c.Purpose, &c.ChallengeVersion, &c.UserVersion)
	return c, adminAuthRecord(err)
}
func (s adminAuthStore) ReadMailLease(ctx context.Context, id string) (identity.MailLease, error) {
	var l identity.MailLease
	err := s.db.QueryRow(ctx, `SELECT lease_owner,lease_until FROM admin_auth_mail WHERE id=$1 AND state='sending' FOR UPDATE`, id).Scan(&l.Owner, &l.Until)
	return l, adminAuthRecord(err)
}
func (s adminAuthStore) CompleteMail(ctx context.Context, id, state string, next time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE admin_auth_mail SET state=$2,next_attempt_at=$3,lease_owner=NULL,lease_until=NULL,
 encrypted_message=CASE WHEN $2 IN ('sent','failed') THEN ''::bytea ELSE encrypted_message END WHERE id=$1`, id, state, next)
	return err
}
func (s adminAuthStore) MarkMailDelivery(ctx context.Context, d identity.Domain, token, invite string, sent bool, now time.Time) error {
	if d != identity.Admin || invite != "" {
		return identity.ErrInvalid
	}
	_, err := s.db.Exec(ctx, `UPDATE admin_auth_challenges SET delivery_failed=NOT $2, delivered_at=CASE WHEN $2 THEN $3 ELSE delivered_at END WHERE token_hash=$1`, token, sent, now)
	return err
}
