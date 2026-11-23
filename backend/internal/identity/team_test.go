package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

func teamOwner(t *testing.T) (*Service, Session, Workspace, *time.Time) {
	t.Helper()
	s, now := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	w, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Reauthenticate(ctx, session, fixturePassword, ""); err != nil {
		t.Fatal(err)
	}
	return s, session, w, now
}
func teamActor(t *testing.T, s *Service, email string) Session {
	t.Helper()
	id := NewID()
	hash, err := passwordHash(fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,$2,$3,$4)", id, email, hash, s.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	session, _, err := s.Login(context.Background(), Merchant, email, fixturePassword, "", "client:"+email)
	if err != nil {
		t.Fatal(err)
	}
	return session
}
func TestWorkspaceInvitationRequiresExplicitMatchingAcceptance(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	recipient := teamActor(t, s, "member@example.test")
	mail := &captureSender{}
	s.cfg.Sender = mail
	invite, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, recipient.Email, "member", "key")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, recipient.Email, "member", "key")
	if err != nil || again.ID != invite.ID || !again.ExpiresAt.Equal(invite.ExpiresAt) {
		t.Fatal("invite retry changed result", err)
	}
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "different@example.test", "member", "key"); !errors.Is(err, ErrConflict) {
		t.Fatal("invite key accepted different payload", err)
	}
	if _, err := s.WorkspaceService(recipient).GetWorkspace(ctx, workspaceActor(recipient), w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("pending invitation granted access", err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	token := emailToken(t, mail)
	preview, err := s.PreviewWorkspaceInvite(ctx, token)
	if err != nil || preview.Email != recipient.Email || preview.WorkspaceID != w.ID || preview.Role != "member" {
		t.Fatal("invite preview lost binding", err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, owner, token, "accept"); !errors.Is(err, ErrForbidden) {
		t.Fatal("wrong email accepted invitation", err)
	}
	joined, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "accept")
	if err != nil || joined.WorkspaceID != w.ID {
		t.Fatal(err)
	}
	replay, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "accept")
	if err != nil || replay != joined {
		t.Fatal("accept replay changed membership", err)
	}
	got, err := s.WorkspaceService(recipient).GetWorkspace(ctx, workspaceActor(recipient), w.ID)
	if err != nil || got.Role != "member" || !got.CanConfirmFees {
		t.Fatal("member lost role or limited fee confirmation", err)
	}
}
func TestWorkspaceInvitationRegistersDirectlyIntoTargetSpace(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "new-member@example.test", "member", "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := s.RegisterInvited(ctx, "new-member@example.test", fixturePassword, emailToken(t, mail), "registration", "new-client")
	if err != nil {
		t.Fatal(err)
	}
	if result.WorkspaceID != w.ID || result.InitialAllowance != "not_configured" {
		t.Fatal("registration changed invitation scope")
	}
	session, _, err := s.Login(ctx, Merchant, "new-member@example.test", fixturePassword, "", "new-client")
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil || current.ID != w.ID || current.Role != "member" {
		t.Fatal("invited registration created private owner space", err)
	}
	var spaces int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM workspaces").Scan(&spaces); err != nil || spaces != 1 {
		t.Fatal("extra private space was created", spaces, err)
	}
}
func TestTeamAdministratorCannotGrantHighRolesOrManageOwners(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	admin := teamActor(t, s, "team-admin@example.test")
	member := teamActor(t, s, "team-member@example.test")
	s.cfg.Sender = &captureSender{}
	for _, u := range []struct {
		session Session
		role    string
	}{{admin, "admin"}, {member, "member"}} {
		if _, err := fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,$3)", w.ID, u.session.UserID, u.role); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Reauthenticate(ctx, admin, fixturePassword, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IssueWorkspaceInvite(ctx, admin, w.ID, "other@example.test", "member", "allowed"); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"owner", "admin"} {
		if _, err := s.IssueWorkspaceInvite(ctx, admin, w.ID, "high@example.test", role, "forbidden:"+role); !errors.Is(err, ErrForbidden) {
			t.Fatal("admin granted high role", err)
		}
	}
	if _, err := s.UpdateWorkspaceMember(ctx, admin, w.ID, member.UserID, "admin", "0"); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin promoted member", err)
	}
	if err := s.RemoveWorkspaceMember(ctx, admin, w.ID, owner.UserID, "0"); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin removed owner", err)
	}
	if _, err := s.IssueWorkspaceInvite(ctx, member, w.ID, "other@example.test", "member", "no"); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary member invited", err)
	}
}
func TestLastOwnerProtectionAndConcurrentRemoval(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.RemoveWorkspaceMember(ctx, owner, w.ID, owner.UserID, "0"); !errors.Is(err, ErrLastOwner) {
		t.Fatal("last owner was removable", err)
	}
	if _, err := s.UpdateWorkspaceMember(ctx, owner, w.ID, owner.UserID, "member", "0"); !errors.Is(err, ErrLastOwner) {
		t.Fatal("last owner was demotable", err)
	}
	other := teamActor(t, s, "second-owner@example.test")
	if _, err := fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'owner')", w.ID, other.UserID); err != nil {
		t.Fatal(err)
	}
	if err := s.Reauthenticate(ctx, other, fixturePassword, ""); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, pair := range [][2]Session{{owner, other}, {other, owner}} {
		wg.Add(1)
		go func(pair [2]Session) {
			defer wg.Done()
			results <- s.RemoveWorkspaceMember(ctx, pair[0], w.ID, pair[1].UserID, "0")
		}(pair)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrLastOwner) && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrForbidden) {
			t.Fatal("concurrent removal failed unexpectedly", err)
		}
	}
	var count int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM workspace_memberships WHERE workspace_id=$1 AND role='owner'", w.ID).Scan(&count); err != nil || count != 1 || successes != 1 {
		t.Fatal("concurrent removal lost ownership", count, successes, err)
	}
}
func TestTeamRevocationExpiryIssuerWithdrawalAndFreshness(t *testing.T) {
	s, owner, w, now := teamOwner(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	recipient := teamActor(t, s, "invitee@example.test")
	inv, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, recipient.Email, "member", "revoked")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	old := emailToken(t, mail)
	if err := s.RevokeWorkspaceInvite(ctx, owner, w.ID, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, recipient, old, "accept"); !errors.Is(err, ErrInvalid) {
		t.Fatal("revoked invitation accepted", err)
	}
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, recipient.Email, "member", "issuer"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	token := emailToken(t, mail)
	if _, err := fixtureDB(t, s).Exec("UPDATE workspace_memberships SET role='member' WHERE user_id=$1 AND workspace_id=$2", owner.UserID, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "accept"); !errors.Is(err, ErrInvalid) {
		t.Fatal("withdrawn issuer still granted membership", err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE workspace_memberships SET role='owner' WHERE user_id=$1 AND workspace_id=$2", owner.UserID, w.ID); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(6 * time.Minute)
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "fresh@example.test", "member", "fresh"); !errors.Is(err, ErrReauthentication) {
		t.Fatal("stale step-up granted invite", err)
	}
	*now = now.Add(7 * 24 * time.Hour)
	recipient, _, err = s.Login(ctx, Merchant, recipient.Email, fixturePassword, "", "renewed-client")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "expired"); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired team invitation accepted", err)
	}
}

func TestTeamMemberReadsAreScopedSearchableAndPaged(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	member := teamActor(t, s, "listing@example.test")
	if _, err := fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')", w.ID, member.UserID); err != nil {
		t.Fatal(err)
	}
	page, err := s.ListTeamMembers(ctx, owner, w.ID, "", "", 1)
	if err != nil || len(page.Items) != 1 || page.PageInfo.NextCursor == nil {
		t.Fatal("members page not bounded", err)
	}
	next, err := s.ListTeamMembers(ctx, owner, w.ID, "", *page.PageInfo.NextCursor, 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].UserID == page.Items[0].UserID {
		t.Fatal("member pagination changed scope", err)
	}
	if _, err := s.ListTeamMembers(ctx, owner, w.ID, "different", *page.PageInfo.NextCursor, 1); !errors.Is(err, ErrInvalid) {
		t.Fatal("cursor reused across search", err)
	}
	found, err := s.ListTeamMembers(ctx, member, w.ID, "listing", "", 20)
	if err != nil || len(found.Items) != 1 || found.Items[0].UserID != member.UserID {
		t.Fatal("member search returned foreign identities", err)
	}
	if _, err := s.ListTeamMembers(ctx, member, NewID(), "", "", 20); !errors.Is(err, ErrNotFound) {
		t.Fatal("member listing crossed workspace", err)
	}
}
func TestTeamInvitationListsRequireManager(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	member := teamActor(t, s, "reader@example.test")
	s.cfg.Sender = &captureSender{}
	if _, err := fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')", w.ID, member.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListTeamInvitations(ctx, member, w.ID, "", 20); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary member read pending invite emails", err)
	}
	for _, email := range []string{"invite-list-a@example.test", "invite-list-b@example.test"} {
		if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, email, "member", email); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.ListTeamInvitations(ctx, owner, w.ID, "", 1)
	if err != nil || len(page.Items) != 1 || page.PageInfo.NextCursor == nil || page.Items[0].Status != "pending" {
		t.Fatal("invites page not bounded", err)
	}
	next, err := s.ListTeamInvitations(ctx, owner, w.ID, *page.PageInfo.NextCursor, 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID {
		t.Fatal("invite pagination invalid", err)
	}
}

func TestWorkspaceInvitationReceiptPreservesDatabaseTimestampPrecision(t *testing.T) {
	s, owner, w, now := teamOwner(t)
	*now = now.Add(123456789 * time.Nanosecond)
	s.cfg.Sender = &captureSender{}
	ctx := context.Background()
	first, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "timestamp@example.test", "member", "time")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "timestamp@example.test", "member", "time")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(again)
	if !bytes.Equal(a, b) {
		t.Fatalf("immutable invite receipt changed after database roundtrip: %s vs %s", a, b)
	}
}

func TestMembershipRevisionIsNotReusedAfterRejoin(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	member := teamActor(t, s, "rejoin@example.test")
	mail := &captureSender{}
	s.cfg.Sender = mail
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, member.Email, "member", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, member, emailToken(t, mail), "accept-first"); err != nil {
		t.Fatal(err)
	}
	before, err := s.ListTeamMembers(ctx, owner, w.ID, member.Email, "", 20)
	if err != nil || len(before.Items) != 1 {
		t.Fatal(err)
	}
	oldRevision := before.Items[0].Revision
	if err := s.RemoveWorkspaceMember(ctx, owner, w.ID, member.UserID, oldRevision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, member.Email, "member", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProcessMailBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptWorkspaceInvite(ctx, member, emailToken(t, mail), "accept-second"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateWorkspaceMember(ctx, owner, w.ID, member.UserID, "admin", oldRevision); !errors.Is(err, ErrConflict) {
		t.Fatal("old relationship request changed rejoined member", err)
	}
	if err := s.RemoveWorkspaceMember(ctx, owner, w.ID, member.UserID, oldRevision); !errors.Is(err, ErrConflict) {
		t.Fatal("old relationship request removed rejoined member", err)
	}
	current, err := s.WorkspaceService(member).GetWorkspace(ctx, workspaceActor(member), w.ID)
	if err != nil || current.Role != "member" {
		t.Fatal("stale request escalated replacement relationship", err)
	}
}
func TestReinvitationReplacesAnIssuerWithoutCurrentAuthority(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	nextOwner := teamActor(t, s, "current-owner@example.test")
	mail := &captureSender{}
	s.cfg.Sender = mail
	if _, err := fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'owner')", w.ID, nextOwner.UserID); err != nil {
		t.Fatal(err)
	}
	if err := s.Reauthenticate(ctx, nextOwner, fixturePassword, ""); err != nil {
		t.Fatal(err)
	}
	old, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, "replacement@example.test", "member", "old")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveWorkspaceMember(ctx, nextOwner, w.ID, owner.UserID, "0"); err != nil {
		t.Fatal(err)
	}
	current, err := s.IssueWorkspaceInvite(ctx, nextOwner, w.ID, "replacement@example.test", "member", "new")
	if err != nil || current.ID == old.ID {
		t.Fatal("current manager reused invitation from removed issuer", err)
	}
	if sent, _ := s.ProcessMailBatch(ctx); sent != 1 {
		t.Fatal("replacement invitation did not send", sent)
	}
	preview, err := s.PreviewWorkspaceInvite(ctx, emailToken(t, mail))
	if err != nil || preview.WorkspaceID != w.ID {
		t.Fatal("replacement invitation unusable", err)
	}
}

func TestTeamManagementAuditFailureRollsBackAndRemovalPreservesResources(t *testing.T) {
	s, owner, w, _ := teamOwner(t)
	ctx := context.Background()
	member := teamActor(t, s, "audit-target@example.test")
	fallback, err := s.WorkspaceService(member).EnsureWorkspace(ctx, workspaceActor(member))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureDB(t, s).Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')", w.ID, member.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureDB(t, s).Exec("UPDATE merchant_users SET default_workspace_id=$1 WHERE id=$2", w.ID, member.UserID); err != nil {
		t.Fatal(err)
	}
	project := NewID()
	if _, err = fixtureDB(t, s).Exec("INSERT INTO projects(id,workspace_id,name) VALUES($1,$2,'retained')", project, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = fixtureDB(t, s).Exec("ALTER TABLE identity_audit ADD CONSTRAINT fixture_team_audit_failure CHECK (action NOT IN ('member_removed','member_role_changed'))"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateWorkspaceMember(ctx, owner, w.ID, member.UserID, "admin", "0"); err == nil {
		t.Fatal("role change ignored failed audit")
	}
	if err = s.RemoveWorkspaceMember(ctx, owner, w.ID, member.UserID, "0"); err == nil {
		t.Fatal("removal ignored failed audit")
	}
	var role, revision, pointer string
	if err = fixtureDB(t, s).QueryRow("SELECT m.role,m.revision::text,u.default_workspace_id::text FROM workspace_memberships m JOIN merchant_users u ON u.id=m.user_id WHERE m.workspace_id=$1 AND m.user_id=$2", w.ID, member.UserID).Scan(&role, &revision, &pointer); err != nil || role != "member" || revision != "0" || pointer != w.ID {
		t.Fatal("audit failure left partial role, revision or default pointer", role, revision, pointer, err)
	}
	if _, err = fixtureDB(t, s).Exec("ALTER TABLE identity_audit DROP CONSTRAINT fixture_team_audit_failure"); err != nil {
		t.Fatal(err)
	}
	changed, err := s.UpdateWorkspaceMember(ctx, owner, w.ID, member.UserID, "admin", "0")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RemoveWorkspaceMember(ctx, owner, w.ID, member.UserID, changed.Revision); err != nil {
		t.Fatal(err)
	}
	if err = fixtureDB(t, s).QueryRow("SELECT default_workspace_id::text FROM merchant_users WHERE id=$1", member.UserID).Scan(&pointer); err != nil || pointer != fallback.ID {
		t.Fatal("removal lost fallback default", pointer, err)
	}
	var projects, audits int
	if err = fixtureDB(t, s).QueryRow("SELECT count(*) FROM projects WHERE id=$1 AND workspace_id=$2", project, w.ID).Scan(&projects); err != nil || projects != 1 {
		t.Fatal("removal deleted workspace resources", err)
	}
	if err = fixtureDB(t, s).QueryRow("SELECT count(*) FROM identity_audit WHERE workspace_id=$1 AND actor_id=$2 AND target_id=$3 AND ((action='member_role_changed' AND details->>'beforeRole'='member' AND details->>'afterRole'='admin') OR (action='member_removed' AND details->>'beforeRole'='admin'))", w.ID, owner.UserID, member.UserID).Scan(&audits); err != nil || audits != 2 {
		t.Fatal("management audit lost scope or role transition", audits, err)
	}
	if _, err = s.WorkspaceService(member).GetWorkspace(ctx, workspaceActor(member), w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("removed member retained workspace access", err)
	}
}
