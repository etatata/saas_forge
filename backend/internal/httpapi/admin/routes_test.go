package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminusecase "saasforge.local/backend/internal/admin/usecase"
	identityfacts "saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/platformconfig"
	"saasforge.local/backend/internal/workspace"
)

func TestWriteRouteAuditsUsingSessionActor(t *testing.T) {
	auditor := &fakeAuditor{}
	provider := &fakeProvider{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
		Auditor:       auditor,
		Provider:      provider,
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || auditor.record.ActorUserID != "admin-1" || provider.key != "replicate" {
		t.Fatalf("status=%d audit=%#v provider=%q", recorder.Code, auditor.record, provider.key)
	}
}

func TestCatalogTierListReturnsEmptyCatalogWhenNoTiersConfigured(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/catalog/tiers", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != "[]" {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestWriteRouteRequiresConfiguredStepUp(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		StepUp:        func(_, proof string) bool { return proof == "proof" },
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("missing step-up status=%d", recorder.Code)
	}
	request.Header.Set("X-Admin-Step-Up", "proof")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("valid step-up status=%d", recorder.Code)
	}
}

func TestPriceRoutePublishesThroughSemanticPort(t *testing.T) {
	prices := &fakePricePublisher{}
	router := NewRouter(Dependencies{VerifySession: func(string) bool { return true }, Prices: prices})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/prices", strings.NewReader(`{"capability_id":"cap-1","provider_id":"provider-1","credits":12}`))
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted || prices.capabilityID != "cap-1" || prices.credits != 12 {
		t.Fatalf("status=%d publisher=%#v", recorder.Code, prices)
	}
}

func TestContentPublishRouteUsesCanonicalContentPort(t *testing.T) {
	content := &fakeContentPublisher{}
	router := NewRouter(Dependencies{VerifySession: func(string) bool { return true }, Content: content})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/content/publish", strings.NewReader(`{"locale":"zh-CN","slug":"home"}`))
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted || content.locale != "zh-CN" || content.slug != "home" {
		t.Fatalf("status=%d content=%#v", recorder.Code, content)
	}
}

func TestPlatformConfigWriteRequiresDedicatedPermission(t *testing.T) {
	repo := platformconfig.NewRepository(platformconfig.NewRegistry())
	called := false
	router := NewRouter(Dependencies{
		VerifySession:  func(string) bool { return true },
		ResolveActor:   func(string) (string, bool) { return "admin-1", true },
		StepUp:         func(string, string) bool { return true },
		PlatformConfig: platformconfig.RepositoryManager{Repository: repo},
		CheckPermission: func(_ context.Context, _ string, permission string) bool {
			called = true
			return permission == "platform-config.read"
		},
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/platform-config/mail/draft", strings.NewReader(`{"payload":{"provider":"resend","from":"robot@example.test","api_key":"secret"},"reason":"rotate"}`))
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	request.Header.Set("Idempotency-Key", "draft-1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || !called || len(repo.Audit("mail")) != 0 {
		t.Fatalf("unauthorized configuration write accepted: code=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestUserAdminRoutesUseUserPermissionsAndCanonicalSurface(t *testing.T) {
	users := &fakeUserAdmin{}
	permissions := map[string]bool{"user.read": true, "user.manage": true}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
		CheckPermission: func(_ context.Context, _, permission string) bool {
			return permissions[permission]
		},
		UserAdmin: users,
		FreshAdminSession: func(context.Context, string, string) bool {
			return true
		},
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?limit=7&q=user@example.com", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || users.actor != "admin-1" || users.query != "user@example.com" || users.limit != 7 {
		t.Fatalf("list status=%d actor=%q query=%q limit=%d", recorder.Code, users.actor, users.query, users.limit)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/u1/disable", strings.NewReader(`{"reason":"policy"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRF-Token", "csrf")
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || users.disabled != true || users.reason != "policy" {
		t.Fatalf("disable status=%d disabled=%t reason=%q", recorder.Code, users.disabled, users.reason)
	}

	permissions["user.manage"] = false
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("missing user.manage status=%d", recorder.Code)
	}
}

func TestUserAdminWriteRequiresFreshMFAAndCSRF(t *testing.T) {
	users := &fakeUserAdmin{}
	fresh := false
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
		CheckPermission: func(_ context.Context, _, permission string) bool {
			return permission == "user.manage"
		},
		FreshAdminSession: func(context.Context, string, string) bool { return fresh },
		UserAdmin:         users,
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/u1/disable", strings.NewReader(`{"reason":"policy"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || users.called {
		t.Fatalf("stale MFA accepted status=%d called=%t", recorder.Code, users.called)
	}
	fresh = true
	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/u1/disable", strings.NewReader(`{"reason":"policy"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "wrong"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || users.called {
		t.Fatalf("invalid CSRF accepted status=%d called=%t", recorder.Code, users.called)
	}
}

func TestWorkspaceAdminRoutesUseUserPermissions(t *testing.T) {
	spaces := &fakeWorkspaceAdmin{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
		CheckPermission: func(_ context.Context, _, permission string) bool {
			return permission == "user.read" || permission == "user.manage"
		},
		FreshAdminSession: func(context.Context, string, string) bool { return true },
		WorkspaceAdmin:    spaces,
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/workspaces?limit=5", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || spaces.listActor != "admin-1" || spaces.limit != 5 {
		t.Fatalf("workspace list status=%d actor=%q limit=%d", recorder.Code, spaces.listActor, spaces.limit)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/workspaces/w1/restrict", strings.NewReader(`{"reason":"risk"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-CSRF-Token", "csrf")
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || spaces.restrict != true || spaces.reason != "risk" {
		t.Fatalf("workspace restriction status=%d restricted=%t reason=%q", recorder.Code, spaces.restrict, spaces.reason)
	}
}

type fakeUserAdmin struct {
	actor, query, reason string
	limit                int
	disabled, called     bool
}

func (f *fakeUserAdmin) ListUsers(_ context.Context, actor, query, _ string, limit int) (identityfacts.UserPage, error) {
	f.actor, f.query, f.limit = actor, query, limit
	return identityfacts.UserPage{Items: []identityfacts.UserSummary{}, PageInfo: identityfacts.ConsolePageInfo{}}, nil
}
func (f *fakeUserAdmin) GetUser(_ context.Context, _ string, _ string) (identityfacts.UserDetail, error) {
	return identityfacts.UserDetail{Memberships: []identityfacts.UserMembership{}, Invitations: []identityfacts.UserInvitationRecord{}, RecentLogins: []time.Time{}}, nil
}
func (f *fakeUserAdmin) SetUserStatus(_ context.Context, _ string, _ string, disabled bool, reason string) (identityfacts.UserSummary, error) {
	f.called, f.disabled, f.reason = true, disabled, reason
	return identityfacts.UserSummary{Status: "disabled"}, nil
}

type fakeWorkspaceAdmin struct {
	listActor, reason string
	limit             int
	restrict          bool
}

func (f *fakeWorkspaceAdmin) ListAdminWorkspaces(_ context.Context, actor, _, _ string, limit int) (workspace.AdminWorkspacePage, error) {
	f.listActor, f.limit = actor, limit
	return workspace.AdminWorkspacePage{Items: []workspace.AdminWorkspaceSummary{}, PageInfo: workspace.ConsolePageInfo{}}, nil
}
func (f *fakeWorkspaceAdmin) GetAdminWorkspace(_ context.Context, _, _ string) (workspace.AdminWorkspaceDetail, error) {
	return workspace.AdminWorkspaceDetail{Members: []workspace.AdminWorkspaceMember{}, Usage: []workspace.UsageSummaryItem{}}, nil
}
func (f *fakeWorkspaceAdmin) SetWorkspaceRestriction(_ context.Context, _, _ string, restricted bool, reason string) (workspace.AdminWorkspaceDetail, error) {
	f.restrict, f.reason = restricted, reason
	return workspace.AdminWorkspaceDetail{Members: []workspace.AdminWorkspaceMember{}, Usage: []workspace.UsageSummaryItem{}}, nil
}

type fakeProvider struct{ key string }

func (f *fakeProvider) ActivateProvider(_ context.Context, key string) error {
	f.key = key
	return nil
}

type fakePricePublisher struct {
	capabilityID string
	providerID   string
	credits      int64
}

type fakeContentPublisher struct{ locale, slug string }

func (f *fakeContentPublisher) Publish(_ context.Context, locale, slug string) error {
	f.locale, f.slug = locale, slug
	return nil
}

func (f *fakePricePublisher) PublishPrice(_ context.Context, capabilityID, providerID string, credits int64) error {
	f.capabilityID, f.providerID, f.credits = capabilityID, providerID, credits
	return nil
}

type fakeAuditor struct{ record adminusecase.AuditRecord }

func (f *fakeAuditor) AppendAudit(_ context.Context, record adminusecase.AuditRecord) error {
	f.record = record
	return nil
}
