package workspace

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/kernel"
	"strings"
	"testing"
	"time"
)

// Unused capabilities panic through the embedded interface: each test declares
// only the persistence facts needed by the real domain use case.
type memorySession struct {
	Session
	space          Workspace
	receipt        *WorkspaceCreation
	hash           string
	member         bool
	count          int
	current        TeamMember
	actorRole      string
	accepted       *string
	inviter        string
	email          string
	auditErr       error
	authErr        error
	verifies       int
	inserted       int
	revoked        bool
	inviteReceipt  *RegistrationInvitation
	inviteHash     string
	invitationRole string
	issued         int
	mailErr        error
	delivered      int
}

func (m *memorySession) Verify(_ context.Context, a kernel.Actor, _ bool) (Account, error) {
	m.verifies++
	return Account{ID: a.UserID, Email: m.email}, m.authErr
}
func (m *memorySession) NameAndRole(context.Context, string, string, bool) (string, string, error) {
	return m.space.Name, m.actorRole, nil
}
func (m *memorySession) WorkspaceForMember(context.Context, string, string) (Workspace, error) {
	return m.space, nil
}
func (m *memorySession) CreationReceipt(_ context.Context, _, _ string, id, name, hash *string) error {
	if m.receipt == nil {
		return ErrNotFound
	}
	*id = m.receipt.WorkspaceID
	*name = m.receipt.Name
	*hash = m.hash
	return nil
}
func (m *memorySession) HasMember(_ context.Context, _, _ string, v *bool) error {
	*v = m.member
	return nil
}
func (m *memorySession) InsertSpace(_ context.Context, id, name string) error {
	m.space = Workspace{ID: id, Name: name}
	m.inserted++
	return nil
}
func (m *memorySession) InsertOwner(context.Context, string, string) error {
	m.member = true
	return nil
}
func (m *memorySession) SetDefault(context.Context, string, string, bool) error { return nil }
func (m *memorySession) SaveCreationReceipt(_ context.Context, _, _, hash, id, name string) error {
	m.receipt = &WorkspaceCreation{WorkspaceID: id, Name: name}
	m.hash = hash
	return nil
}
func (m *memorySession) Audit(context.Context, AuditEntry) error { return m.auditErr }
func (m *memorySession) LockSpaceRevision(_ context.Context, _ string, v *string) error {
	*v = m.space.Revision
	return nil
}
func (m *memorySession) MemberRole(_ context.Context, _, _ string, v *string) error {
	*v = m.actorRole
	return nil
}
func (m *memorySession) RenameSpace(_ context.Context, name, _ string) error {
	m.space.Name = name
	return nil
}
func (m *memorySession) RenamedWorkspace(context.Context, string, string) (Workspace, error) {
	return m.space, nil
}
func (m *memorySession) LockUsers(context.Context, kernel.Actor, string) error { return nil }
func (m *memorySession) Fresh(context.Context, kernel.Actor) error             { return m.authErr }
func (m *memorySession) MemberDetails(context.Context, string, string) (TeamMember, error) {
	return m.current, nil
}
func (m *memorySession) MemberRoleRevision(_ context.Context, _, _ string, role, revision *string) error {
	*role = m.current.Role
	*revision = m.current.Revision
	return nil
}
func (m *memorySession) OwnerCount(_ context.Context, _ string, v *int) error {
	*v = m.count
	return nil
}
func (m *memorySession) ChangeMemberRole(_ context.Context, role, _, _ string) error {
	m.current.Role = role
	return nil
}
func (m *memorySession) AdvanceSpace(context.Context, string) error { return nil }
func (m *memorySession) MemberRevision(_ context.Context, _, _ string, v *string) error {
	*v = "8"
	return nil
}
func (m *memorySession) AlternateSpace(_ context.Context, _, _ string, v **string) error {
	*v = nil
	return nil
}
func (m *memorySession) SwitchDefault(context.Context, string, string, *string) error { return nil }
func (m *memorySession) DeleteMember(context.Context, string, string) error {
	m.member = false
	return nil
}
func (m *memorySession) InvitationTarget(_ context.Context, _ string, id, email, wid *string) error {
	*id = "invite"
	*email = m.email
	*wid = m.space.ID
	return nil
}
func (m *memorySession) EmailLock(context.Context, string) error { return nil }
func (m *memorySession) LockSpaceForAcceptance(_ context.Context, _ string, v *string) error {
	*v = m.space.ID
	return nil
}
func (m *memorySession) LockInvitationAcceptance(_ context.Context, _, _, _ string, _ time.Time, role, issuer *string, accepted **string) error {
	*role = "member"
	*issuer = "issuer"
	*accepted = m.accepted
	return nil
}
func (m *memorySession) HasAcceptedMember(_ context.Context, _, _ string, v *bool) error {
	*v = m.member
	return nil
}
func (m *memorySession) ActiveInviterRole(_ context.Context, _, _ string, v *string) error {
	*v = m.inviter
	return nil
}
func (m *memorySession) InsertMember(context.Context, string, string, string) error {
	m.member = true
	m.inserted++
	return nil
}
func (m *memorySession) AcceptInvitation(_ context.Context, _ time.Time, uid, _, _, _, _ string) error {
	m.accepted = &uid
	return nil
}
func (m *memorySession) LockInvitationTarget(context.Context, string, *string) error { return nil }
func (m *memorySession) AcceptRegisteredInvitation(_ context.Context, _ time.Time, _, _, _, _, _, _ string) error {
	return nil
}
func memoryService(m *memorySession) *Service {
	return New(m, Hooks{Sign: digest, Now: func() time.Time { return time.Unix(100, 0) }, Transact: func(_ context.Context, fn func(Session) error) error {
		before := *m
		if err := fn(m); err != nil {
			*m = before
			return err
		}
		return nil
	}})
}

var userActor = kernel.Actor{Domain: kernel.User, UserID: "user"}

func TestReadDerivesFeePermissionFromCurrentRole(t *testing.T) {
	m := &memorySession{space: Workspace{Role: "owner"}}
	got, err := memoryService(m).GetWorkspace(context.Background(), userActor, "space")
	if err != nil || !got.CanConfirmFees {
		t.Fatalf("owner fee permission: %+v %v", got, err)
	}
	m.space.Role = "member"
	m.space.CanConfirmFees = false
	got, err = memoryService(m).GetWorkspace(context.Background(), userActor, "space")
	if err != nil || !got.CanConfirmFees {
		t.Fatalf("stale fee permission: %+v %v", got, err)
	}
}
func TestCreationReceiptReplayAndAuditRollback(t *testing.T) {
	ctx := context.Background()
	m := &memorySession{}
	s := memoryService(m)
	first, err := s.CreateWorkspace(ctx, userActor, " name ", "request")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateWorkspace(ctx, userActor, "name", "request")
	if err != nil || again != first || m.inserted != 1 {
		t.Fatalf("replay %+v %v inserted=%d", again, err, m.inserted)
	}
	if _, err = s.CreateWorkspace(ctx, userActor, "different", "request"); !errors.Is(err, ErrConflict) {
		t.Fatalf("payload drift %v", err)
	}
	m.member = false
	if _, err = s.CreateWorkspace(ctx, userActor, "name", "request"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed creator replay %v", err)
	}
	failure := errors.New("audit failed")
	m = &memorySession{auditErr: failure}
	if _, err = memoryService(m).CreateWorkspace(ctx, userActor, "name", "request"); !errors.Is(err, failure) || m.inserted != 0 || m.member || m.receipt != nil {
		t.Fatalf("partial creation: %+v %v", m, err)
	}
}
func TestRenameRequiresCurrentRevisionAndRole(t *testing.T) {
	ctx := context.Background()
	m := &memorySession{space: Workspace{Name: "old", Revision: "7"}, actorRole: "owner"}
	s := memoryService(m)
	if _, err := s.RenameWorkspace(ctx, userActor, "space", "new", "6"); !errors.Is(err, ErrConflict) || m.space.Name != "old" {
		t.Fatalf("stale rename: %v %+v", err, m.space)
	}
	m.actorRole = "member"
	if _, err := s.RenameWorkspace(ctx, userActor, "space", "new", "7"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member rename %v", err)
	}
	m.actorRole = "owner"
	m.auditErr = errors.New("audit failed")
	if _, err := s.RenameWorkspace(ctx, userActor, "space", "new", "7"); !errors.Is(err, m.auditErr) || m.space.Name != "old" {
		t.Fatalf("rename rollback %v %+v", err, m.space)
	}
}
func TestLastOwnerAndMemberRevision(t *testing.T) {
	for _, remove := range []bool{false, true} {
		m := &memorySession{actorRole: "owner", member: true, count: 1, current: TeamMember{Role: "owner", Revision: "7"}}
		s := memoryService(m)
		var err error
		if remove {
			err = s.RemoveWorkspaceMember(context.Background(), userActor, "space", "target", "7")
		} else {
			_, err = s.UpdateWorkspaceMember(context.Background(), userActor, "space", "target", "member", "7")
		}
		if !errors.Is(err, ErrLastOwner) || !m.member || m.current.Role != "owner" {
			t.Fatalf("last owner removal=%v err=%v", remove, err)
		}
		m.count = 2
		if remove {
			err = s.RemoveWorkspaceMember(context.Background(), userActor, "space", "target", "6")
		} else {
			_, err = s.UpdateWorkspaceMember(context.Background(), userActor, "space", "target", "member", "6")
		}
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("stale member revision %v", err)
		}
	}
}
func TestAcceptInvitationRechecksIssuerAndNeverRestoresRemovedMember(t *testing.T) {
	ctx := context.Background()
	m := &memorySession{email: "member@example.test", space: Workspace{ID: "space"}, inviter: "member"}
	s := memoryService(m)
	token := strings.Repeat("t", 32)
	if _, err := s.AcceptWorkspaceInvite(ctx, userActor, token, "key"); !errors.Is(err, ErrInvalid) || m.member {
		t.Fatalf("revoked issuer %v", err)
	}
	m.inviter = "owner"
	m.auditErr = errors.New("audit failed")
	if _, err := s.AcceptWorkspaceInvite(ctx, userActor, token, "key"); !errors.Is(err, m.auditErr) || m.member || m.accepted != nil {
		t.Fatalf("accept rollback %v", err)
	}
	m.auditErr = nil
	if _, err := s.AcceptWorkspaceInvite(ctx, userActor, token, "key"); err != nil || !m.member {
		t.Fatalf("accept %v", err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, userActor, token, "key"); err != nil || m.inserted != 1 {
		t.Fatalf("accept replay %v", err)
	}
	m.member = false
	if _, err := s.AcceptWorkspaceInvite(ctx, userActor, token, "key"); !errors.Is(err, ErrInvalid) || m.member {
		t.Fatalf("removed acceptance replay %v", err)
	}
}

type waitingAccess struct {
	Access
	afterLock func()
}

func (a waitingAccess) NameAndRole(context.Context, string, string, bool) (string, string, error) {
	a.afterLock()
	return "space", "owner", nil
}
func TestAuthorizationRechecksPrivateSessionAfterLockWait(t *testing.T) {
	revoked := false
	calls := 0
	err := Authorize(context.Background(), kernel.Actor{Domain: kernel.User, UserID: "u", WorkspaceID: "w"}, waitingAccess{afterLock: func() { revoked = true }}, func(_ context.Context, lock bool) error {
		calls++
		if lock && calls != 1 {
			t.Fatal("account lock repeated after workspace lock")
		}
		if revoked {
			return kernel.ErrUnauthenticated
		}
		return nil
	})
	if !errors.Is(err, kernel.ErrUnauthenticated) || calls != 2 {
		t.Fatalf("waited authorization accepted revoked session: calls=%d err=%v", calls, err)
	}
}
func TestMemberMutationsRollbackOnAuditFailure(t *testing.T) {
	for _, remove := range []bool{false, true} {
		failure := errors.New("audit failed")
		m := &memorySession{actorRole: "owner", member: true, count: 2, current: TeamMember{Role: "owner", Revision: "7"}, auditErr: failure}
		s := memoryService(m)
		var err error
		if remove {
			err = s.RemoveWorkspaceMember(context.Background(), userActor, "space", "target", "7")
		} else {
			_, err = s.UpdateWorkspaceMember(context.Background(), userActor, "space", "target", "member", "7")
		}
		if !errors.Is(err, failure) || !m.member || m.current.Role != "owner" {
			t.Fatalf("member rollback remove=%v: %+v %v", remove, m, err)
		}
	}
}
func TestRegistrationJoinParticipatesInCallerRollback(t *testing.T) {
	m := &memorySession{auditErr: errors.New("audit failed")}
	s := memoryService(m)
	err := s.hooks.Transact(context.Background(), func(tx Session) error {
		return s.AddRegisteredMember(context.Background(), tx, "uid", "wid", "admin", "invite")
	})
	if !errors.Is(err, m.auditErr) || m.member || m.inserted != 0 {
		t.Fatalf("partial registered membership: %+v %v", m, err)
	}
}

func (m *memorySession) InvitationReceipt(_ context.Context, _, _, _ string, id *string, expires *time.Time, hash *string) error {
	if m.inviteReceipt == nil {
		return ErrNotFound
	}
	*id = m.inviteReceipt.ID
	*expires = m.inviteReceipt.ExpiresAt
	*hash = m.inviteHash
	return nil
}
func (m *memorySession) HasMemberEmail(_ context.Context, _, _ string, exists *bool) error {
	*exists = m.member
	return nil
}
func (m *memorySession) ActiveInvitation(context.Context, string, string, time.Time, *string, *time.Time, *string, *string) error {
	return ErrNotFound
}
func (m *memorySession) RevokePriorInvitations(context.Context, time.Time, string, string) error {
	return nil
}
func (m *memorySession) InsertInvitation(_ context.Context, id, email, _, _ string, _, expires time.Time, _, _, role string) error {
	m.inviteReceipt = &RegistrationInvitation{ID: id, ExpiresAt: expires}
	m.invitationRole = role
	m.issued++
	return nil
}
func (m *memorySession) EnqueueInvite(context.Context, string, string, string, time.Time, time.Time, string, string) error {
	if m.mailErr != nil {
		return m.mailErr
	}
	m.delivered++
	return nil
}
func (m *memorySession) SaveInvitationReceipt(_ context.Context, _, _, _, hash, _ string) error {
	m.inviteHash = hash
	return nil
}
func (m *memorySession) InvitationEmail(_ context.Context, _, _ string, email *string) error {
	*email = m.email
	return nil
}
func (m *memorySession) LockInvitationRevocation(_ context.Context, _, _ string, role *string, acceptedAt, revokedAt **time.Time) error {
	*role = m.invitationRole
	if m.accepted != nil {
		at := time.Unix(1, 0)
		*acceptedAt = &at
	}
	if m.revoked {
		at := time.Unix(2, 0)
		*revokedAt = &at
	}
	return nil
}
func (m *memorySession) RevokeInvitation(context.Context, time.Time, string) error {
	m.revoked = true
	return nil
}
func invitationService(m *memorySession) *Service {
	s := memoryService(m)
	s.hooks.NormalizeEmail = func(email string) (string, error) { return strings.ToLower(strings.TrimSpace(email)), nil }
	s.hooks.HasSender = true
	return s
}
func TestInvitationIssueReplayDriftAndOutboxRollback(t *testing.T) {
	ctx := context.Background()
	m := &memorySession{actorRole: "owner"}
	s := invitationService(m)
	first, err := s.IssueWorkspaceInvite(ctx, userActor, "space", "TEST@example.test", "admin", "key")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.IssueWorkspaceInvite(ctx, userActor, "space", "test@example.test", "admin", "key")
	if err != nil || again != first || m.issued != 1 || m.delivered != 1 {
		t.Fatalf("invitation replay %+v %v %+v", again, err, m)
	}
	if _, err = s.IssueWorkspaceInvite(ctx, userActor, "space", "test@example.test", "member", "key"); !errors.Is(err, ErrConflict) {
		t.Fatalf("invitation payload drift %v", err)
	}
	m = &memorySession{actorRole: "owner", mailErr: errors.New("outbox failed")}
	if _, err = invitationService(m).IssueWorkspaceInvite(ctx, userActor, "space", "test@example.test", "member", "key"); !errors.Is(err, m.mailErr) || m.issued != 0 || m.inviteReceipt != nil {
		t.Fatalf("partial invitation: %+v %v", m, err)
	}
	m = &memorySession{actorRole: "admin"}
	if _, err = invitationService(m).IssueWorkspaceInvite(ctx, userActor, "space", "test@example.test", "owner", "key"); !errors.Is(err, ErrForbidden) || m.issued != 0 {
		t.Fatalf("admin granted owner %v", err)
	}
}
func TestInvitationRevokePreservesAcceptanceAndAuditAtomicity(t *testing.T) {
	ctx := context.Background()
	m := &memorySession{actorRole: "owner", invitationRole: "member", email: "member@example.test", auditErr: errors.New("audit failed")}
	s := invitationService(m)
	if err := s.RevokeWorkspaceInvite(ctx, userActor, "space", "invite"); !errors.Is(err, m.auditErr) || m.revoked {
		t.Fatalf("revocation audit rollback: %+v %v", m, err)
	}
	m.auditErr = nil
	if err := s.RevokeWorkspaceInvite(ctx, userActor, "space", "invite"); err != nil || !m.revoked {
		t.Fatalf("revoke %v", err)
	}
	if err := s.RevokeWorkspaceInvite(ctx, userActor, "space", "invite"); err != nil {
		t.Fatalf("revoke replay %v", err)
	}
	uid := "member"
	m.accepted = &uid
	m.revoked = false
	if err := s.RevokeWorkspaceInvite(ctx, userActor, "space", "invite"); !errors.Is(err, ErrConflict) || m.revoked {
		t.Fatalf("revoked accepted invitation %v", err)
	}
}
