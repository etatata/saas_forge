package identity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func merchantSession(t *testing.T, s *Service) Session {
	t.Helper()
	seedMerchant(t, s)
	session, _, err := s.Login(context.Background(), Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	return session
}
func TestDefaultWorkspaceInitializationIsConcurrentAndIdempotent(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	results := make(chan Workspace, 4)
	failures := make(chan error, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
			if err != nil {
				failures <- err
			} else {
				results <- w
			}
		}()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	id := ""
	for w := range results {
		if id != "" && id != w.ID {
			t.Fatal("duplicate default workspace")
		}
		id = w.ID
		if w.Role != "owner" || !w.CanConfirmFees {
			t.Fatal("default owner privileges missing")
		}
	}
	page, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), "", 100)
	list := page.Items
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatal("default membership was not stable", err)
	}
}
func TestWorkspaceReadsRequireCurrentMembershipAndMerchantSession(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	w, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil {
		t.Fatal(err)
	}
	foreign := NewID()
	if _, err := fixtureDB(t, s).Exec("INSERT INTO workspaces(id,name) VALUES ($1,'another tenant')", foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceService(session).GetWorkspace(ctx, workspaceActor(session), foreign); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign workspace was visible", err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE merchant_users SET default_workspace_id=NULL WHERE id=$1", session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2", w.ID, session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceService(session).GetWorkspace(ctx, workspaceActor(session), w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("removed member retained access", err)
	}
	session.IdentityDomain = Admin
	if _, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), "", 100); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin session silently became merchant", err)
	}
}

func TestWorkspaceCreationIsAtomicIdempotentAndValidatesNames(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	for _, name := range []string{"  ", strings.Repeat("店", 81), "abc\nDEF"} {
		if _, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), name, "invalid"); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid name accepted", err)
		}
	}
	result, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), "  门店😀  ", "stable-key")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), "门店😀", "stable-key")
	if err != nil || again != result {
		t.Fatal("retry changed creation result", err)
	}
	if _, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), "different", "stable-key"); !errors.Is(err, ErrConflict) {
		t.Fatal("key payload conflict not rejected", err)
	}
	w, err := s.WorkspaceService(session).GetWorkspace(ctx, workspaceActor(session), result.WorkspaceID)
	if err != nil || w.Role != "owner" || w.Name != "门店😀" {
		t.Fatal("creation omitted owner membership", err)
	}
	def, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil || def.ID != w.ID {
		t.Fatal("first created space did not become default", err)
	}
	// A failed audit must roll back workspace, membership, default and receipt together.
	if _, err := fixtureDB(t, s).Exec("ALTER TABLE identity_audit ADD CONSTRAINT reject_space_creation CHECK(action <> 'workspace_created') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), "must-roll-back", "failed"); err == nil {
		t.Fatal("failed audit was ignored")
	}
	page, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), "", 100)
	list := page.Items
	if err != nil || len(list) != 1 {
		t.Fatal("failed creation left partial space", err)
	}
}
func TestConcurrentWorkspaceCreationReturnsOneReceipt(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	var wg sync.WaitGroup
	ids := make(chan string, 4)
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), "same", "same-key")
			if e != nil {
				errs <- e
			} else {
				ids <- r.WorkspaceID
			}
		}()
	}
	wg.Wait()
	close(errs)
	close(ids)
	for e := range errs {
		t.Fatal(e)
	}
	id := ""
	for got := range ids {
		if id != "" && id != got {
			t.Fatal("duplicate workspace for concurrent retry")
		}
		id = got
	}
	page, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), "", 100)
	list := page.Items
	if err != nil || len(list) != 1 {
		t.Fatal("retry created extra memberships", err)
	}
}
func TestWorkspaceRenameCurrentRoleAndRevision(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	w, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.WorkspaceService(session).RenameWorkspace(ctx, workspaceActor(session), w.ID, "新名称", w.Revision)
	if err != nil || saved.Revision == w.Revision {
		t.Fatal("rename did not increment revision", err)
	}
	var target string
	if err := fixtureDB(t, s).QueryRow("SELECT target_id::text FROM identity_audit WHERE action='workspace_renamed'").Scan(&target); err != nil || target != w.ID {
		t.Fatal("rename audit cannot identify workspace", err)
	}

	if _, err := s.WorkspaceService(session).RenameWorkspace(ctx, workspaceActor(session), w.ID, "stale", w.Revision); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision overwrote name", err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE workspace_memberships SET role='member' WHERE workspace_id=$1", w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceService(session).RenameWorkspace(ctx, workspaceActor(session), w.ID, "forbidden", saved.Revision); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary member renamed workspace", err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE workspace_memberships SET role='admin' WHERE workspace_id=$1", w.ID); err != nil {
		t.Fatal(err)
	}
	current, err := s.WorkspaceService(session).GetWorkspace(ctx, workspaceActor(session), w.ID)
	if err != nil || !current.CanConfirmFees {
		t.Fatal("admin cannot confirm fees", err)
	}
	if _, err := s.WorkspaceService(session).RenameWorkspace(ctx, workspaceActor(session), w.ID, "管理员维护", saved.Revision); err != nil {
		t.Fatal(err)
	}
}
func TestDefaultWorkspaceCompositeForeignKeyRejectsAnotherUsersMembership(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	w, err := s.WorkspaceService(session).EnsureWorkspace(ctx, workspaceActor(session))
	if err != nil {
		t.Fatal(err)
	}
	other := NewID()
	if _, err := fixtureDB(t, s).Exec("INSERT INTO merchant_users(id,email,password_hash) VALUES ($1,'other@example.test','test-no-login')", other); err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE merchant_users SET default_workspace_id=$1 WHERE id=$2", w.ID, other); err == nil {
		t.Fatal("default pointer accepted another account's membership")
	}
}
func TestWorkspacePaginationIsBoundedAndAccountBound(t *testing.T) {
	s, _ := fixture(t)
	session := merchantSession(t, s)
	ctx := context.Background()
	for _, key := range []string{"a", "b", "c"} {
		if _, err := s.WorkspaceService(session).CreateWorkspace(ctx, workspaceActor(session), key, key); err != nil {
			t.Fatal(err)
		}
	}
	one, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), "", 2)
	if err != nil || len(one.Items) != 2 || one.PageInfo.NextCursor == nil {
		t.Fatal("first page not bounded", err)
	}
	two, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), *one.PageInfo.NextCursor, 2)
	if err != nil || len(two.Items) != 1 || two.PageInfo.NextCursor != nil {
		t.Fatal("last page invalid", err)
	}
	for _, w := range one.Items {
		if w.ID == two.Items[0].ID {
			t.Fatal("pagination repeated workspace")
		}
	}
	if _, err := s.WorkspaceService(session).ListWorkspacePage(ctx, workspaceActor(session), *one.PageInfo.NextCursor+"x", 2); !errors.Is(err, ErrInvalid) {
		t.Fatal("forged cursor accepted")
	}
	other := NewID()
	hash, err := passwordHash(fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,'cursor-other@example.test',$2,$3)", other, hash, s.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	otherSession, _, err := s.Login(ctx, Merchant, "cursor-other@example.test", fixturePassword, "", "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.WorkspaceService(otherSession).ListWorkspacePage(ctx, workspaceActor(otherSession), *one.PageInfo.NextCursor, 2); !errors.Is(err, ErrInvalid) {
		t.Fatal("cursor crossed account", err)
	}
}
