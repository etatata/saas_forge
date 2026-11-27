package facts

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"time"
)

// Store is a semantic identity persistence capability. Transaction callbacks
// receive an implementation bound to the caller's one transaction.
type Store interface {
	MailStore
	CheckReady(context.Context) error
	RegistrationStore
	WorkspaceStore
	MerchantStore
	AdminStore
	EmailStore
	AuthorizationStore
	CredentialStore
	AccountStore
	ProfileStore
	AppendAudit(context.Context, AuditRecord) error
}
type AccountRecord struct {
	ID, Email, PasswordHash, Status string
	SecurityVersion                 int64
	VerifiedAt                      *time.Time
	MFACiphertext                   []byte
	TOTPCounter                     int64
	Permissions                     []string
}
type AuditRecord struct {
	ID                                               string
	Domain                                           Domain
	ActorID, ActorRef, TargetID, WorkspaceID, Action string
	Details                                          map[string]any
}
type AccountStore interface {
	ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error)
	SessionValid(context.Context, Domain, string, string, int64, time.Time) (bool, error)
}
type ProfileStore interface {
	ReadProfile(context.Context, string) (Profile, error)
	SaveProfile(context.Context, string, string, string) error
	InsertAvatar(context.Context, string, string, string, int) error
	SetAvatar(context.Context, string, string) error
	AvatarMetadata(context.Context, string, string) (string, int, error)
}

type SessionRecord struct {
	UserID            string
	SecurityVersion   int64
	ExpiresAt         time.Time
	ReauthenticatedAt *time.Time
}
type CredentialStore interface {
	IncrementBudget(context.Context, Domain, string, time.Time, time.Time) (int, error)
	ClearBudget(context.Context, Domain, string, string) error
	SetTOTPCounter(context.Context, string, int64) error
	CreateSession(context.Context, Domain, string, string, int64, time.Time, time.Time) error
	ReadSession(context.Context, Domain, string, time.Time) (SessionRecord, error)
	RevokeSession(context.Context, Domain, string, time.Time) error
	RevokeUserSessions(context.Context, Domain, string, time.Time) error
	MarkReauthenticated(context.Context, Domain, string, string, int64, time.Time) (bool, error)
	SessionFresh(context.Context, Domain, string, string, time.Time, time.Time) (bool, error)
	SetPassword(context.Context, Domain, string, string) error
}

type AuthorizationStore interface {
	LockAdminShared(context.Context, string) error
	LockAdminManagers(context.Context, []string) error
	LockMerchantAccounts(context.Context, []string) ([]string, error)
	AdminManagerCount(context.Context, []string) (int, error)
}

type Domain = kernel.Domain

const (
	Merchant = kernel.Merchant
	Admin    = kernel.Admin
)

var (
	ErrNotFound        = kernel.ErrNotFound
	ErrInvalid         = kernel.ErrInvalid
	ErrUnauthenticated = kernel.ErrUnauthenticated
)

type ChallengeRecord struct {
	TokenDigest, UserID, Purpose string
	SecurityVersion              int64
	CreatedAt, ExpiresAt         time.Time
}
type MailRecord struct {
	ID                   string
	Domain               Domain
	UserID, TokenDigest  string
	EncryptedMessage     []byte
	CreatedAt, ExpiresAt time.Time
	Kind, InvitationID   string
}

type Profile struct {
	UserID              string  `json:"userId"`
	Email               string  `json:"email"`
	Nickname            string  `json:"nickname"`
	UILocale            string  `json:"uiLocale"`
	Revision            string  `json:"revision"`
	AvatarVersion       *string `json:"avatarVersion"`
	AvatarUploadEnabled bool    `json:"avatarUploadEnabled"`
}

type ProfileInput struct {
	Nickname         string `json:"nickname"`
	UILocale         string `json:"uiLocale"`
	ExpectedRevision string `json:"expectedRevision"`
}

type ConsolePageInfo struct {
	NextCursor *string `json:"nextCursor"`
}

type AdminAccount struct {
	ID                  string     `json:"id"`
	Email               string     `json:"email"`
	Status              string     `json:"status"`
	Permissions         []string   `json:"permissions"`
	CreatedAt           time.Time  `json:"createdAt"`
	ActivationExpiresAt *time.Time `json:"activationExpiresAt"`
	LastLoginAt         *time.Time `json:"lastLoginAt"`
}

type AdminAccountPage struct {
	Items    []AdminAccount  `json:"items"`
	PageInfo ConsolePageInfo `json:"pageInfo"`
}

type AdminAuditEntry struct {
	ID                string    `json:"id"`
	Action            string    `json:"action"`
	ActorEmail        *string   `json:"actorEmail"`
	TargetID          *string   `json:"targetId"`
	TargetDomain      string    `json:"targetDomain"`
	Reason            string    `json:"reason"`
	PermissionsBefore []string  `json:"permissionsBefore"`
	PermissionsAfter  []string  `json:"permissionsAfter"`
	OccurredAt        time.Time `json:"occurredAt"`
}

type AdminAccountDetail struct {
	Account AdminAccount      `json:"account"`
	Audit   []AdminAuditEntry `json:"audit"`
}

type AdminActivation struct {
	Email  string `json:"email"`
	Secret string `json:"secret"`
	URI    string `json:"otpauthUri"`
}

type MerchantUserSummary struct {
	ID             string    `json:"id"`
	MaskedEmail    string    `json:"maskedEmail"`
	Status         string    `json:"status"`
	EmailVerified  bool      `json:"emailVerified"`
	CreatedAt      time.Time `json:"createdAt"`
	WorkspaceCount int       `json:"workspaceCount"`
}

type MerchantUserPage struct {
	Items    []MerchantUserSummary `json:"items"`
	PageInfo ConsolePageInfo       `json:"pageInfo"`
}

type MerchantMembership struct {
	WorkspaceID         string    `json:"workspaceId"`
	WorkspaceName       string    `json:"workspaceName"`
	Role                string    `json:"role"`
	JoinedAt            time.Time `json:"joinedAt"`
	WorkspaceRestricted bool      `json:"workspaceRestricted"`
}

type MerchantInvitationRecord struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Role           string     `json:"role"`
	WorkspaceName  *string    `json:"workspaceName"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
	AcceptedAt     *time.Time `json:"acceptedAt"`
	RevokedAt      *time.Time `json:"revokedAt"`
	DeliveredAt    *time.Time `json:"deliveredAt"`
	DeliveryFailed bool       `json:"deliveryFailed"`
}

type MerchantUserDetail struct {
	User         MerchantUserSummary        `json:"user"`
	Memberships  []MerchantMembership       `json:"memberships"`
	Invitations  []MerchantInvitationRecord `json:"invitations"`
	RecentLogins []time.Time                `json:"recentLogins"`
}

type EmailStore interface {
	InvalidateChallenges(context.Context, Domain, string, string, time.Time) error
	InsertChallenge(context.Context, Domain, ChallengeRecord) error
	EnqueueMail(context.Context, MailRecord) error
	FindChallenge(context.Context, Domain, string, string, time.Time, bool) (ChallengeRecord, error)
	ConsumeChallenge(context.Context, Domain, string, time.Time) error
	VerifyEmail(context.Context, Domain, string, time.Time) error
}

type AdminProvisionRecord struct {
	ID, Email, PasswordHash string
	MFACiphertext           []byte
	Permissions             []string
	Status                  string
	ActivationRequired      bool
	CreatedAt               time.Time
}
type AdminStore interface {
	ReadAdminAccount(context.Context, string) (AdminAccount, error)
	ListAdminAccounts(context.Context, time.Time, string, int) ([]AdminAccount, error)
	ReadAdminAudit(context.Context, string) ([]AdminAuditEntry, error)
	AdminEmailExists(context.Context, string) (bool, error)
	InsertAdmin(context.Context, AdminProvisionRecord) error
	SetAdminPermissions(context.Context, string, []string) error
	AdminActivationRequired(context.Context, string) (bool, error)
	SetAccountStatus(context.Context, Domain, string, string) error
	SetMFA(context.Context, string, []byte, int64) error
	ActivationEmail(context.Context, string, time.Time) (string, error)
	ActivateAdmin(context.Context, string, string, time.Time, int64) error
}

type MerchantUserRecord struct {
	User  MerchantUserSummary
	Email string
}
type MerchantFilter struct {
	ID, Email, Last string
	Before          time.Time
	Limit           int
}
type MerchantStore interface {
	ListMerchantUsers(context.Context, MerchantFilter) ([]MerchantUserRecord, error)
	ReadMerchantUser(context.Context, string) (MerchantUserRecord, error)
	ReadMerchantHistory(context.Context, string, string) (MerchantUserDetail, error)
}

type RegistrationRecord struct {
	ID, Kind, TargetWorkspaceID, IssuerID, Role                      string
	AcceptedUserID, AcceptedWorkspaceID, AcceptedEventID, PayloadMAC *string
	ExpiresAt                                                        time.Time
}
type RevocationRecord struct{ AcceptedAt, RevokedAt *time.Time }
type RegistrationStore interface {
	MerchantEmailExists(context.Context, string) (bool, error)
	ActiveBootstrapInvitation(context.Context, string, time.Time) (RegistrationRecord, error)
	RevokeBootstrapInvitations(context.Context, string, time.Time) error
	InsertBootstrapInvitation(context.Context, string, string, string, string, time.Time, time.Time) error
	BootstrapInvitationEmail(context.Context, string) (string, error)
	LockInvitationRevocation(context.Context, string) (RevocationRecord, error)
	RevokeRegistrationInvitation(context.Context, string, time.Time) error
	FindRegistrationInvitation(context.Context, string, string, time.Time) (RegistrationRecord, error)
	LockRegistrationInvitation(context.Context, string, string, string, time.Time) (RegistrationRecord, error)
	RegisteredUserActive(context.Context, string, string) (bool, error)
	InsertMerchant(context.Context, string, string, string, time.Time) error
	InsertEligibility(context.Context, string, string, string, string, time.Time) error
	AcceptBootstrapInvitation(context.Context, string, string, string, string, string, string, time.Time) error
	DeliverableInvitation(context.Context, string, string, time.Time) (RegistrationRecord, error)
}

type MailJob struct {
	ID, UserID, TokenDigest, Owner, Kind, InvitationID string
	Domain                                             Domain
	Data                                               []byte
	Attempts                                           int
}
type MailLease struct {
	Owner string
	Until time.Time
}
type ChallengeDeliveryRecord struct {
	Status, Purpose               string
	ChallengeVersion, UserVersion int64
}
type MailStore interface {
	ExpireMail(context.Context, time.Time, int) error
	ClaimMail(context.Context, time.Time, string, time.Time, int) (MailJob, bool, error)
	ReadChallengeDelivery(context.Context, Domain, string, string, time.Time) (ChallengeDeliveryRecord, error)
	ReadMailLease(context.Context, string) (MailLease, error)
	CompleteMail(context.Context, string, string, time.Time) error
	MarkMailDelivery(context.Context, Domain, string, string, bool, time.Time) error
}
