package workspacestore

import (
	"context"
	"time"
)

func (s *Store) InsertOwner(ctx context.Context, wid string, uid string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES ($1,$2,'owner')", wid, uid)
	return err
}
func (s *Store) RenamedWorkspace(ctx context.Context, wid string, uid string) (Workspace, error) {
	return scanWorkspace(s.q.QueryRowContext(ctx, "SELECT w.id::text,w.name,m.role,w.revision::text,(SELECT count(*) FROM workspace_memberships cm WHERE cm.workspace_id=w.id),w.restricted_at IS NOT NULL FROM workspaces w JOIN workspace_memberships m ON m.workspace_id=w.id WHERE w.id::text=$1 AND m.user_id=$2", wid, uid))
}
func (s *Store) RenameSpace(ctx context.Context, name string, wid string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspaces SET name=$1,revision=revision+1 WHERE id::text=$2", name, wid)
	return err
}
func (s *Store) MemberRole(ctx context.Context, wid string, uid string, role *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT role FROM workspace_memberships WHERE workspace_id::text=$1 AND user_id=$2", wid, uid).Scan(role))
}
func (s *Store) LockSpaceRevision(ctx context.Context, wid string, revision *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT revision::text FROM workspaces WHERE id::text=$1 FOR UPDATE", wid).Scan(revision))
}
func (s *Store) SaveCreationReceipt(ctx context.Context, uid string, key string, nameHash string, wid string, name string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspace_create_requests(user_id,idempotency_key,name_hash,workspace_id,original_name) VALUES ($1,$2,$3,$4,$5)", uid, key, nameHash, wid, name)
	return err
}
func (s *Store) InsertSpace(ctx context.Context, wid string, name string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspaces(id,name) VALUES ($1,$2)", wid, name)
	return err
}
func (s *Store) HasMember(ctx context.Context, wid string, uid string, exists *bool) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2)", wid, uid).Scan(exists))
}
func (s *Store) CreationReceipt(ctx context.Context, uid string, key string, wid *string, name *string, nameHash *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT workspace_id::text,original_name,name_hash FROM workspace_create_requests WHERE user_id=$1 AND idempotency_key=$2", uid, key).Scan(wid, name, nameHash))
}
func (s *Store) WorkspaceForMember(ctx context.Context, uid string, wid string) (Workspace, error) {
	return scanWorkspace(s.q.QueryRowContext(ctx, "SELECT w.id::text,w.name,m.role,w.revision::text,(SELECT count(*) FROM workspace_memberships cm WHERE cm.workspace_id=w.id),w.restricted_at IS NOT NULL FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id WHERE m.user_id=$1 AND w.id::text=$2", uid, wid))
}
func (s *Store) FirstWorkspace(ctx context.Context, uid string) (Workspace, error) {
	return scanWorkspace(s.q.QueryRowContext(ctx, `SELECT w.id::text,w.name,m.role,w.revision::text,(SELECT count(*) FROM workspace_memberships cm WHERE cm.workspace_id=w.id),w.restricted_at IS NOT NULL FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id WHERE m.user_id=$1 ORDER BY m.created_at,w.id LIMIT 1`, uid))
}
func (s *Store) DefaultWorkspace(ctx context.Context, uid string) (Workspace, error) {
	return scanWorkspace(s.q.QueryRowContext(ctx, `SELECT w.id::text,w.name,m.role,w.revision::text,(SELECT count(*) FROM workspace_memberships cm WHERE cm.workspace_id=w.id),w.restricted_at IS NOT NULL FROM identity_workspace_accounts u
   JOIN workspace_memberships m ON m.user_id=u.id AND m.workspace_id=u.default_workspace_id JOIN workspaces w ON w.id=m.workspace_id WHERE u.id=$1`, uid))
}
func (s *Store) AdvanceSpace(ctx context.Context, wid string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspaces SET revision=revision+1 WHERE id::text=$1", wid)
	return err
}
func (s *Store) DeleteMember(ctx context.Context, wid string, uid string) error {
	_, err := s.q.ExecContext(ctx, "DELETE FROM workspace_memberships WHERE workspace_id::text=$1 AND user_id::text=$2", wid, uid)
	return err
}
func (s *Store) AlternateSpace(ctx context.Context, uid string, excludedWid string, nextWid **string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT (SELECT workspace_id::text FROM workspace_memberships WHERE user_id::text=$1 AND workspace_id::text<>$2 ORDER BY created_at,workspace_id LIMIT 1)", uid, excludedWid).Scan(nextWid))
}
func (s *Store) OwnerCount(ctx context.Context, wid string, count *int) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT count(*) FROM workspace_memberships WHERE workspace_id::text=$1 AND role='owner'", wid).Scan(count))
}
func (s *Store) MemberRoleRevision(ctx context.Context, wid string, uid string, role *string, revision *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT role,revision::text FROM workspace_memberships WHERE workspace_id::text=$1 AND user_id::text=$2", wid, uid).Scan(role, revision))
}
func (s *Store) MemberRevision(ctx context.Context, wid string, uid string, revision *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT revision::text FROM workspace_memberships WHERE workspace_id::text=$1 AND user_id::text=$2", wid, uid).Scan(revision))
}
func (s *Store) ChangeMemberRole(ctx context.Context, role string, wid string, uid string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_memberships SET role=$1,revision=revision+1 WHERE workspace_id::text=$2 AND user_id::text=$3", role, wid, uid)
	return err
}
func (s *Store) MemberDetails(ctx context.Context, wid string, uid string) (TeamMember, error) {
	return scanTeamMember(s.q.QueryRowContext(ctx, "SELECT "+teamMemberColumns+" FROM workspace_memberships m JOIN identity_workspace_accounts u ON u.id=m.user_id WHERE m.workspace_id::text=$1 AND m.user_id::text=$2", wid, uid))
}
func (s *Store) AcceptInvitation(ctx context.Context, at time.Time, uid string, wid string, mac string, key string, id string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_invitations SET accepted_at=$1,accepted_user_id=$2,accepted_workspace_id=$3,accepted_payload_mac=$4,accepted_key=$5 WHERE id=$6", at, uid, wid, mac, key, id)
	return err
}
func (s *Store) InsertMember(ctx context.Context, wid string, uid string, role string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,$3)", wid, uid, role)
	return err
}
func (s *Store) HasAcceptedMember(ctx context.Context, wid string, uid string, exists *bool) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_memberships WHERE workspace_id::text=$1 AND user_id=$2)", wid, uid).Scan(exists))
}
func (s *Store) LockInvitationAcceptance(ctx context.Context, id string, email string, tokenDigest string, now time.Time, role *string, issuer *string, acceptedUID **string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT requested_role,issuer_user_id::text,accepted_user_id::text FROM workspace_invitations WHERE id=$1 AND email=$2 AND token_digest=$3 AND revoked_at IS NULL AND expires_at>$4 AND delivered_at IS NOT NULL AND NOT delivery_failed FOR UPDATE", id, email, tokenDigest, now).Scan(role, issuer, acceptedUID))
}
func (s *Store) LockSpaceForAcceptance(ctx context.Context, wid string, id *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT id::text FROM workspaces WHERE id::text=$1 FOR UPDATE", wid).Scan(id))
}
func (s *Store) InvitationTarget(ctx context.Context, tokenDigest string, id *string, email *string, wid *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT id::text,email,target_workspace_id::text FROM workspace_invitations WHERE token_digest=$1 AND invitation_kind='workspace'", tokenDigest).Scan(id, email, wid))
}
func (s *Store) InvitationPreview(ctx context.Context, tokenDigest string, now time.Time, wid *string, name *string, email *string, role *string, expires *time.Time, issuer *string) error {
	return mapError(s.q.QueryRowContext(ctx, `SELECT i.target_workspace_id::text,w.name,i.email,i.requested_role,i.expires_at,i.issuer_user_id::text FROM workspace_invitations i JOIN workspaces w ON w.id=i.target_workspace_id WHERE i.token_digest=$1 AND i.invitation_kind='workspace' AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at>$2 AND i.delivered_at IS NOT NULL AND NOT i.delivery_failed`, tokenDigest, now).Scan(wid, name, email, role, expires, issuer))
}
func (s *Store) RevokeInvitation(ctx context.Context, at time.Time, id string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_invitations SET revoked_at=$1 WHERE id::text=$2", at, id)
	return err
}
func (s *Store) LockInvitationRevocation(ctx context.Context, id string, wid string, role *string, acceptedAt **time.Time, revokedAt **time.Time) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT requested_role,accepted_at,revoked_at FROM workspace_invitations WHERE id::text=$1 AND target_workspace_id::text=$2 FOR UPDATE", id, wid).Scan(role, acceptedAt, revokedAt))
}
func (s *Store) InvitationEmail(ctx context.Context, id string, wid string, email *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT email FROM workspace_invitations WHERE id::text=$1 AND target_workspace_id::text=$2 AND invitation_kind='workspace'", id, wid).Scan(email))
}
func (s *Store) SaveInvitationReceipt(ctx context.Context, wid string, uid string, key string, payloadHash string, invitationID string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspace_invite_requests(workspace_id,actor_id,idempotency_key,payload_hash,invitation_id) VALUES($1,$2,$3,$4,$5)", wid, uid, key, payloadHash, invitationID)
	return err
}
func (s *Store) InsertInvitation(ctx context.Context, id string, email string, tokenDigest string, issuerRef string, createdAt time.Time, expiresAt time.Time, wid string, issuerUID string, role string) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO workspace_invitations(id,email,token_digest,issuer_ref,created_at,expires_at,invitation_kind,target_workspace_id,issuer_user_id,requested_role) VALUES($1,$2,$3,$4,$5,$6,'workspace',$7,$8,$9)", id, email, tokenDigest, issuerRef, createdAt, expiresAt, wid, issuerUID, role)
	return err
}
func (s *Store) RevokePriorInvitations(ctx context.Context, at time.Time, wid string, email string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_invitations SET revoked_at=$1 WHERE target_workspace_id::text=$2 AND email=$3 AND revoked_at IS NULL AND accepted_at IS NULL", at, wid, email)
	return err
}
func (s *Store) RevokeReplacedInvitation(ctx context.Context, at time.Time, id string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_invitations SET revoked_at=$1 WHERE id=$2", at, id)
	return err
}
func (s *Store) ActiveInvitation(ctx context.Context, wid string, email string, now time.Time, id *string, expires *time.Time, role *string, issuer *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT id::text,expires_at,requested_role,issuer_user_id::text FROM workspace_invitations WHERE target_workspace_id::text=$1 AND email=$2 AND invitation_kind='workspace' AND revoked_at IS NULL AND accepted_at IS NULL AND expires_at>$3", wid, email, now).Scan(id, expires, role, issuer))
}
func (s *Store) HasMemberEmail(ctx context.Context, wid string, email string, exists *bool) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_memberships m JOIN identity_workspace_accounts u ON u.id=m.user_id WHERE m.workspace_id::text=$1 AND u.email=$2)", wid, email).Scan(exists))
}
func (s *Store) InvitationReceipt(ctx context.Context, wid string, uid string, key string, id *string, expires *time.Time, payloadHash *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT i.id::text,i.expires_at,r.payload_hash FROM workspace_invite_requests r JOIN workspace_invitations i ON i.id=r.invitation_id WHERE r.workspace_id::text=$1 AND r.actor_id=$2 AND r.idempotency_key=$3", wid, uid, key).Scan(id, expires, payloadHash))
}
func (s *Store) AcceptRegisteredInvitation(ctx context.Context, at time.Time, uid string, wid string, event string, mac string, key string, id string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspace_invitations SET accepted_at=$1,accepted_user_id=$2,accepted_workspace_id=$3,accepted_event_id=$4,accepted_payload_mac=$5,accepted_key=$6 WHERE id=$7", at, uid, wid, event, mac, key, id)
	return err
}
func (s *Store) LockInvitationTarget(ctx context.Context, wid string, name *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id::text=$1 FOR UPDATE", wid).Scan(name))
}
func (s *Store) Restriction(ctx context.Context, wid string, restricted *bool) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT restricted_at IS NOT NULL FROM workspaces WHERE id=$1 FOR SHARE", wid).Scan(restricted))
}
func (s *Store) ActiveInviterRole(ctx context.Context, issuer string, wid string, role *string) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT m.role FROM workspace_memberships m JOIN identity_workspace_accounts u ON u.id=m.user_id WHERE m.user_id::text=$1 AND m.workspace_id::text=$2 AND u.status='active' AND u.email_verified_at IS NOT NULL", issuer, wid).Scan(role))
}
func (s *Store) UnrestrictSpace(ctx context.Context, wid string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspaces SET restricted_at=NULL,restriction_reason=NULL,restricted_by=NULL WHERE id=$1", wid)
	return err
}
func (s *Store) RestrictSpace(ctx context.Context, at time.Time, reason string, operator string, wid string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE workspaces SET restricted_at=$1,restriction_reason=$2,restricted_by=$3 WHERE id=$4", at, reason, operator, wid)
	return err
}
func (s *Store) LockRestriction(ctx context.Context, wid string, restricted *bool) error {
	return mapError(s.q.QueryRowContext(ctx, "SELECT restricted_at IS NOT NULL FROM workspaces WHERE id=$1 FOR UPDATE", wid).Scan(restricted))
}
func (s *Store) AdminSpaceDetails(ctx context.Context, wid string, id *string, name *string, createdAt *time.Time, memberCount *int, restrictedAt **time.Time, reason **string, restrictedBy **string) error {
	return mapError(s.q.QueryRowContext(ctx, `SELECT w.id::text,w.name,w.created_at,(SELECT count(*) FROM workspace_memberships m WHERE m.workspace_id=w.id),w.restricted_at,w.restriction_reason,a.email
 FROM workspaces w LEFT JOIN identity_workspace_admins a ON a.id=w.restricted_by WHERE w.id=$1`, wid).Scan(id, name, createdAt, memberCount, restrictedAt, reason, restrictedBy))
}
