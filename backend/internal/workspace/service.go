package workspace

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"time"
)

type Account struct{ ID, Email string }

// Session contains capabilities bound by infrastructure to one query/transaction
// boundary. Identity implementations retain the real private session credentials.
type Session interface {
	Records
	Access
	ListSpaces(context.Context, string, string, int) ([]Workspace, error)
	ListMembers(context.Context, string, string, string, int) ([]TeamMember, error)
	ListInvitations(context.Context, string, string, int) ([]TeamInvitation, []string, error)
	ListAdminSpaces(context.Context, string, bool, time.Time, string, int) ([]AdminWorkspaceSummary, error)
	AdminMembers(context.Context, string) ([]AdminMemberRecord, error)
	Verify(context.Context, kernel.Actor, bool) (Account, error)
	Fresh(context.Context, kernel.Actor) error
	LockUsers(context.Context, kernel.Actor, string) error
	EmailLock(context.Context, string) error
	Audit(context.Context, AuditEntry) error
	SetDefault(context.Context, string, string, bool) error
	SwitchDefault(context.Context, string, string, *string) error
	EnqueueInvite(context.Context, string, string, string, time.Time, time.Time, string, string) error
	AdminAudit(context.Context, string, string, string, string, map[string]any) error
	ReadBalanceAndUsage(context.Context, string, time.Time) (CreditsBalance, []UsageSummaryItem, error)
}
type Access interface {
	MemberRole(context.Context, string, string, *string) error
	Restriction(context.Context, string, *bool) error
	NameAndRole(context.Context, string, string, bool) (string, string, error)
	ActiveInviterRole(context.Context, string, string, *string) error
}
type Hooks struct {
	Transact       func(context.Context, func(Session) error) error
	AdminRead      func(context.Context, kernel.Actor, string) error
	AdminWrite     func(context.Context, kernel.Actor, string, func(Session, string) error) error
	DeliveryError  error
	Sign           func(string) string
	NormalizeEmail func(string) (string, error)
	HasSender      bool
	Now            kernel.Clock
}
type Service struct {
	reader Session
	hooks  Hooks
}

func New(reader Session, hooks Hooks) *Service {
	if hooks.Now == nil {
		hooks.Now = kernel.NowUTC
	}
	return &Service{reader: reader, hooks: hooks}
}

type user struct{ id, email string }

func (s *Service) workspaceUser(ctx context.Context, q Session, actor kernel.Actor, lock bool) (user, error) {
	if q == nil {
		return user{}, kernel.ErrUnauthenticated
	}
	u, err := q.Verify(ctx, actor, lock)
	return user{id: u.ID, email: u.Email}, err
}
func (s *Service) teamWorkspace(ctx context.Context, q Access, uid, wid string, lock bool) (string, string, error) {
	return NameAndRole(ctx, q, uid, wid, lock)
}
func (s *Service) teamFresh(ctx context.Context, tx Session, actor kernel.Actor) error {
	return tx.Fresh(ctx, actor)
}
func (s *Service) lockTeamUsers(ctx context.Context, tx Session, actor kernel.Actor, target string) error {
	return tx.LockUsers(ctx, actor, target)
}
func (s *Service) signature(v string) string { return s.hooks.Sign(v) }
func (s *Service) registrationEmailLock(ctx context.Context, tx Session, email string) error {
	return tx.EmailLock(ctx, email)
}
func optionalString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
