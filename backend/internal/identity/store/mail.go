package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
	"time"
)

func (s *Store) ExpireMail(ctx context.Context, now time.Time, limit int) error {
	_, err := s.q.ExecContext(ctx, "UPDATE identity_mail_outbox SET state='failed',encrypted_message=''::bytea WHERE state IN ('pending','sending') AND (lease_until IS NULL OR lease_until<=$1) AND (expires_at<=$1 OR attempts>=$2)", now, limit)
	return err
}
func (s *Store) ClaimMail(ctx context.Context, now time.Time, owner string, until time.Time, limit int) (identity.MailJob, bool, error) {
	j := identity.MailJob{Owner: owner}
	err := s.q.QueryRowContext(ctx, `SELECT id::text,identity_domain,COALESCE(user_id::text,''),token_digest,encrypted_message,attempts,message_kind,COALESCE(registration_invite_id::text,'') FROM identity_mail_outbox
 WHERE ((state='pending' AND next_attempt_at<=$1) OR (state='sending' AND lease_until<=$1)) AND expires_at>$1 AND attempts<$2
 ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1`, now, limit).Scan(&j.ID, &j.Domain, &j.UserID, &j.TokenDigest, &j.Data, &j.Attempts, &j.Kind, &j.InvitationID)
	if err != nil {
		if missing(err) == identity.ErrNotFound {
			return identity.MailJob{}, false, nil
		}
		return j, false, err
	}
	_, err = s.q.ExecContext(ctx, "UPDATE identity_mail_outbox SET state='sending',lease_owner=$1,lease_until=$2,attempts=attempts+1 WHERE id=$3", owner, until, j.ID)
	return j, true, err
}
func (s *Store) ReadChallengeDelivery(ctx context.Context, d identity.Domain, token, uid string, now time.Time) (identity.ChallengeDeliveryRecord, error) {
	users, _, challenges, err := tables(d)
	if err != nil {
		return identity.ChallengeDeliveryRecord{}, err
	}
	var r identity.ChallengeDeliveryRecord
	tokenColumn, kindColumn, userColumn := challengeColumns(d)
	err = s.q.QueryRowContext(ctx, "SELECT u.status,c."+kindColumn+",c.security_version,u.security_version FROM "+challenges+" c JOIN "+users+" u ON u.id=c."+userColumn+" WHERE c."+tokenColumn+"=$1 AND c."+userColumn+"=$2 AND c.consumed_at IS NULL AND c.expires_at>$3", token, uid, now).Scan(&r.Status, &r.Purpose, &r.ChallengeVersion, &r.UserVersion)
	return r, missing(err)
}
func (s *Store) ReadMailLease(ctx context.Context, id string) (identity.MailLease, error) {
	var lease identity.MailLease
	err := s.q.QueryRowContext(ctx, "SELECT lease_owner,lease_until FROM identity_mail_outbox WHERE id=$1 AND state='sending' FOR UPDATE", id).Scan(&lease.Owner, &lease.Until)
	return lease, missing(err)
}
func (s *Store) CompleteMail(ctx context.Context, id, state string, next time.Time) error {
	_, err := s.q.ExecContext(ctx, "UPDATE identity_mail_outbox SET state=$1,next_attempt_at=$2,lease_owner=NULL,lease_until=NULL,encrypted_message=CASE WHEN $1 IN ('failed','sent') THEN ''::bytea ELSE encrypted_message END WHERE id=$3", state, next, id)
	return err
}
func (s *Store) MarkMailDelivery(ctx context.Context, d identity.Domain, token, inviteID string, sent bool, now time.Time) error {
	_, _, table, err := tables(d)
	if err != nil {
		return err
	}
	tokenColumn, _, _ := challengeColumns(d)
	where := tokenColumn + "=$3"
	args := []any{now, !sent, token}
	if inviteID != "" {
		table = "registration_invitations"
		where += " AND id::text=$4"
		args = append(args, inviteID)
	}
	_, err = s.q.ExecContext(ctx, "UPDATE "+table+" SET delivery_failed=$2,delivered_at=CASE WHEN $2 THEN delivered_at ELSE $1 END WHERE "+where, args...)
	return err
}
