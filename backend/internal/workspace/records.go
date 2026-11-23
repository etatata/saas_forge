package workspace

import (
	"context"
	"time"
)

type Records interface {
	InsertOwner(ctx context.Context, wid string, uid string) error
	RenamedWorkspace(ctx context.Context, wid string, uid string) (Workspace, error)
	RenameSpace(ctx context.Context, name string, wid string) error
	MemberRole(ctx context.Context, wid string, uid string, role *string) error
	LockSpaceRevision(ctx context.Context, wid string, revision *string) error
	SaveCreationReceipt(ctx context.Context, uid string, key string, nameHash string, wid string, name string) error
	InsertSpace(ctx context.Context, wid string, name string) error
	HasMember(ctx context.Context, wid string, uid string, exists *bool) error
	CreationReceipt(ctx context.Context, uid string, key string, wid *string, name *string, nameHash *string) error
	WorkspaceForMember(ctx context.Context, uid string, wid string) (Workspace, error)
	FirstWorkspace(ctx context.Context, uid string) (Workspace, error)
	DefaultWorkspace(ctx context.Context, uid string) (Workspace, error)
	AdvanceSpace(ctx context.Context, wid string) error
	DeleteMember(ctx context.Context, wid string, uid string) error
	AlternateSpace(ctx context.Context, uid string, excludedWid string, nextWid **string) error
	OwnerCount(ctx context.Context, wid string, count *int) error
	MemberRoleRevision(ctx context.Context, wid string, uid string, role *string, revision *string) error
	MemberRevision(ctx context.Context, wid string, uid string, revision *string) error
	ChangeMemberRole(ctx context.Context, role string, wid string, uid string) error
	MemberDetails(ctx context.Context, wid string, uid string) (TeamMember, error)
	AcceptInvitation(ctx context.Context, at time.Time, uid string, wid string, mac string, key string, id string) error
	InsertMember(ctx context.Context, wid string, uid string, role string) error
	HasAcceptedMember(ctx context.Context, wid string, uid string, exists *bool) error
	LockInvitationAcceptance(ctx context.Context, id string, email string, tokenDigest string, now time.Time, role *string, issuer *string, acceptedUID **string) error
	LockSpaceForAcceptance(ctx context.Context, wid string, id *string) error
	InvitationTarget(ctx context.Context, tokenDigest string, id *string, email *string, wid *string) error
	InvitationPreview(ctx context.Context, tokenDigest string, now time.Time, wid *string, name *string, email *string, role *string, expires *time.Time, issuer *string) error
	RevokeInvitation(ctx context.Context, at time.Time, id string) error
	LockInvitationRevocation(ctx context.Context, id string, wid string, role *string, acceptedAt **time.Time, revokedAt **time.Time) error
	InvitationEmail(ctx context.Context, id string, wid string, email *string) error
	SaveInvitationReceipt(ctx context.Context, wid string, uid string, key string, payloadHash string, invitationID string) error
	InsertInvitation(ctx context.Context, id string, email string, tokenDigest string, issuerRef string, createdAt time.Time, expiresAt time.Time, wid string, issuerUID string, role string) error
	RevokePriorInvitations(ctx context.Context, at time.Time, wid string, email string) error
	RevokeReplacedInvitation(ctx context.Context, at time.Time, id string) error
	ActiveInvitation(ctx context.Context, wid string, email string, now time.Time, id *string, expires *time.Time, role *string, issuer *string) error
	HasMemberEmail(ctx context.Context, wid string, email string, exists *bool) error
	InvitationReceipt(ctx context.Context, wid string, uid string, key string, id *string, expires *time.Time, payloadHash *string) error
	AcceptRegisteredInvitation(ctx context.Context, at time.Time, uid string, wid string, event string, mac string, key string, id string) error
	LockInvitationTarget(ctx context.Context, wid string, name *string) error
	Restriction(ctx context.Context, wid string, restricted *bool) error

	ActiveInviterRole(ctx context.Context, issuer string, wid string, role *string) error
	UnrestrictSpace(ctx context.Context, wid string) error
	RestrictSpace(ctx context.Context, at time.Time, reason string, operator string, wid string) error
	LockRestriction(ctx context.Context, wid string, restricted *bool) error
	AdminSpaceDetails(ctx context.Context, wid string, id *string, name *string, createdAt *time.Time, memberCount *int, restrictedAt **time.Time, reason **string, restrictedBy **string) error
}
