package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
	"time"
)

func (s *Store) MerchantEmailExists(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM merchant_users WHERE email=$1)", email).Scan(&exists)
	return exists, err
}
func (s *Store) ActiveBootstrapInvitation(ctx context.Context, email string, now time.Time) (identity.RegistrationRecord, error) {
	var r identity.RegistrationRecord
	err := s.q.QueryRowContext(ctx, "SELECT id::text,expires_at FROM registration_invitations WHERE invitation_kind='bootstrap' AND email=$1 AND revoked_at IS NULL AND accepted_at IS NULL AND expires_at>$2", email, now).Scan(&r.ID, &r.ExpiresAt)
	return r, missing(err)
}
func (s *Store) RevokeBootstrapInvitations(ctx context.Context, email string, now time.Time) error {
	_, err := s.q.ExecContext(ctx, "UPDATE registration_invitations SET revoked_at=$1 WHERE invitation_kind='bootstrap' AND email=$2 AND revoked_at IS NULL AND accepted_at IS NULL", now, email)
	return err
}
func (s *Store) InsertBootstrapInvitation(ctx context.Context, id, email, token, issuer string, now, expires time.Time) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO registration_invitations(id,email,token_digest,issuer_ref,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6)", id, email, token, issuer, now, expires)
	return err
}
func (s *Store) BootstrapInvitationEmail(ctx context.Context, id string) (string, error) {
	var email string
	err := s.q.QueryRowContext(ctx, "SELECT email FROM registration_invitations WHERE id::text=$1 AND invitation_kind='bootstrap'", id).Scan(&email)
	return email, missing(err)
}
func (s *Store) LockInvitationRevocation(ctx context.Context, id string) (identity.RevocationRecord, error) {
	var r identity.RevocationRecord
	err := s.q.QueryRowContext(ctx, "SELECT accepted_at,revoked_at FROM registration_invitations WHERE id::text=$1 FOR UPDATE", id).Scan(&r.AcceptedAt, &r.RevokedAt)
	return r, missing(err)
}
func (s *Store) RevokeRegistrationInvitation(ctx context.Context, id string, now time.Time) error {
	_, err := s.q.ExecContext(ctx, "UPDATE registration_invitations SET revoked_at=$1 WHERE id::text=$2", now, id)
	return err
}
func (s *Store) FindRegistrationInvitation(ctx context.Context, token, email string, now time.Time) (identity.RegistrationRecord, error) {
	var r identity.RegistrationRecord
	err := s.q.QueryRowContext(ctx, "SELECT id::text,invitation_kind,COALESCE(target_workspace_id::text,'') FROM registration_invitations WHERE token_digest=$1 AND email=$2 AND revoked_at IS NULL AND expires_at>$3 AND delivered_at IS NOT NULL AND NOT delivery_failed", token, email, now).Scan(&r.ID, &r.Kind, &r.TargetWorkspaceID)
	return r, missing(err)
}
func (s *Store) LockRegistrationInvitation(ctx context.Context, id, email, token string, now time.Time) (identity.RegistrationRecord, error) {
	r := identity.RegistrationRecord{ID: id}
	err := s.q.QueryRowContext(ctx, "SELECT accepted_user_id::text,accepted_workspace_id::text,accepted_event_id::text,accepted_payload_mac,COALESCE(issuer_user_id::text,''),requested_role FROM registration_invitations WHERE id=$1 AND email=$2 AND token_digest=$3 AND revoked_at IS NULL AND expires_at>$4 AND delivered_at IS NOT NULL AND NOT delivery_failed FOR UPDATE", id, email, token, now).Scan(&r.AcceptedUserID, &r.AcceptedWorkspaceID, &r.AcceptedEventID, &r.PayloadMAC, &r.IssuerID, &r.Role)
	return r, missing(err)
}
func (s *Store) RegisteredUserActive(ctx context.Context, id, email string) (bool, error) {
	var active bool
	err := s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM merchant_users WHERE id=$1 AND email=$2 AND status='active' AND email_verified_at IS NOT NULL)", id, email).Scan(&active)
	return active, err
}
func (s *Store) InsertMerchant(ctx context.Context, id, email, hash string, now time.Time) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,$2,$3,$4)", id, email, hash, now)
	return err
}
func (s *Store) InsertEligibility(ctx context.Context, id, uid, wid, invite string, now time.Time) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO onboarding_eligibility_events(id,user_id,workspace_id,registration_invite_id,event_type,decision,created_at) VALUES($1,$2,$3,$4,'invited_registration','not_configured',$5)", id, uid, wid, invite, now)
	return err
}
func (s *Store) AcceptBootstrapInvitation(ctx context.Context, id, uid, wid, event, mac, key string, now time.Time) error {
	_, err := s.q.ExecContext(ctx, "UPDATE registration_invitations SET accepted_at=$1,accepted_user_id=$2,accepted_workspace_id=$3,accepted_event_id=$4,accepted_payload_mac=$5,accepted_key=$6 WHERE id=$7 AND invitation_kind='bootstrap'", now, uid, wid, event, mac, key, id)
	return err
}
func (s *Store) DeliverableInvitation(ctx context.Context, id, token string, now time.Time) (identity.RegistrationRecord, error) {
	var r identity.RegistrationRecord
	err := s.q.QueryRowContext(ctx, "SELECT invitation_kind,COALESCE(target_workspace_id::text,''),COALESCE(issuer_user_id::text,''),requested_role FROM registration_invitations WHERE id::text=$1 AND token_digest=$2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at>$3", id, token, now).Scan(&r.Kind, &r.TargetWorkspaceID, &r.IssuerID, &r.Role)
	return r, missing(err)
}
