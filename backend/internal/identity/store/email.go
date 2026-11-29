package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
	"time"
)

func (s *Store) InvalidateChallenges(ctx context.Context, d identity.Domain, uid, purpose string, now time.Time) error {
	_, _, challenges, err := tables(d)
	if err != nil {
		return err
	}
	_, kindColumn, userColumn := challengeColumns(d)
	query := "UPDATE " + challenges + " SET consumed_at=$1 WHERE " + userColumn + "=$2 AND consumed_at IS NULL"
	args := []any{now, uid}
	if purpose != "" {
		query += " AND " + kindColumn + "=$3"
		args = append(args, purpose)
	}
	_, err = s.q.ExecContext(ctx, query, args...)
	return err
}
func (s *Store) InsertChallenge(ctx context.Context, d identity.Domain, c identity.ChallengeRecord) error {
	_, _, challenges, err := tables(d)
	if err != nil {
		return err
	}
	tokenColumn, kindColumn, userColumn := challengeColumns(d)
	if d == identity.User {
		_, err = s.q.ExecContext(ctx, "INSERT INTO "+challenges+"("+tokenColumn+","+userColumn+","+kindColumn+",security_version,created_at,expires_at,email) SELECT $1,$2,$3,$4,$5,$6,email FROM users WHERE id=$2", c.TokenDigest, c.UserID, c.Purpose, c.SecurityVersion, c.CreatedAt, c.ExpiresAt)
		return err
	}
	_, err = s.q.ExecContext(ctx, "INSERT INTO "+challenges+"("+tokenColumn+","+userColumn+","+kindColumn+",security_version,created_at,expires_at) VALUES ($1,$2,$3,$4,$5,$6)", c.TokenDigest, c.UserID, c.Purpose, c.SecurityVersion, c.CreatedAt, c.ExpiresAt)
	return err
}
func (s *Store) EnqueueMail(ctx context.Context, m identity.MailRecord) error {
	kind := m.Kind
	if kind == "" {
		kind = "account_challenge"
	}
	_, err := s.q.ExecContext(ctx, "INSERT INTO identity_mail_outbox(id,identity_domain,user_id,token_digest,encrypted_message,next_attempt_at,expires_at,created_at,message_kind,registration_invite_id) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$6,$8,NULLIF($9,'')::uuid)", m.ID, m.Domain, m.UserID, m.TokenDigest, m.EncryptedMessage, m.CreatedAt, m.ExpiresAt, kind, m.InvitationID)
	return err
}
func (s *Store) FindChallenge(ctx context.Context, d identity.Domain, token, purpose string, now time.Time, lock bool) (identity.ChallengeRecord, error) {
	_, _, challenges, err := tables(d)
	if err != nil {
		return identity.ChallengeRecord{}, err
	}
	tokenColumn, kindColumn, userColumn := challengeColumns(d)
	query := "SELECT " + userColumn + "::text,security_version FROM " + challenges + " WHERE " + tokenColumn + "=$1 AND " + kindColumn + "=$2 AND consumed_at IS NULL AND expires_at>$3 AND delivered_at IS NOT NULL AND NOT delivery_failed"
	if lock {
		query += " FOR UPDATE"
	}
	c := identity.ChallengeRecord{TokenDigest: token, Purpose: purpose}
	err = s.q.QueryRowContext(ctx, query, token, purpose, now).Scan(&c.UserID, &c.SecurityVersion)
	return c, missing(err)
}
func (s *Store) ConsumeChallenge(ctx context.Context, d identity.Domain, token string, now time.Time) error {
	_, _, challenges, err := tables(d)
	if err != nil {
		return err
	}
	tokenColumn, _, _ := challengeColumns(d)
	_, err = s.q.ExecContext(ctx, "UPDATE "+challenges+" SET consumed_at=$1 WHERE "+tokenColumn+"=$2", now, token)
	return err
}

func challengeColumns(d identity.Domain) (token, kind, user string) {
	if d == identity.User {
		return "token_hash", "kind", "user_id"
	}
	return "token_digest", "purpose", "user_id"
}
func (s *Store) VerifyEmail(ctx context.Context, d identity.Domain, uid string, now time.Time) error {
	users, _, _, err := tables(d)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, "UPDATE "+users+" SET email_verified_at=$1 WHERE id=$2", now, uid)
	return err
}
