package user

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"saasforge.local/backend/internal/workspace"
)

func TestUserSurfaceRoutesForwardAfterWorkspaceAuthorization(t *testing.T) {
	surface := &surfaceStub{}
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Workspace: accessibleWorkspaceSurface{}, Notifications: surface, AIRuns: surface})

	request := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces/space-1/notifications", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || surface.notificationUser != "user-1" || surface.notificationWorkspace != "space-1" {
		t.Fatalf("notification status=%d user=%q workspace=%q body=%s", recorder.Code, surface.notificationUser, surface.notificationWorkspace, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/space-1/ai/runs", strings.NewReader(`{"capability":"text-generation","credits":"2"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "run-1")
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || surface.runStarts != 0 {
		t.Fatalf("missing csrf status=%d starts=%d", recorder.Code, surface.runStarts)
	}
}

func TestUserSurfaceRoutesRequireCanonicalWorkspaceAuthorization(t *testing.T) {
	router := NewRouter(Dependencies{
		SessionAuth: routeSessionAuth{},
		Workspace:   inaccessibleWorkspaceSurface{},
	})
	for _, path := range []string{
		"/api/v1/workspaces/other/notifications",
		"/api/v1/workspaces/other/billing/usage",
		"/api/v1/workspaces/other/credits",
		"/api/v1/workspaces/other/subscription",
		"/api/v1/workspaces/other/catalog/skills",
		"/api/v1/workspaces/other/catalog/skills/skill-1",
		"/api/v1/workspaces/other/ai/runs",
		"/api/v1/workspaces/other/ai/runs/run-1",
		"/api/v1/workspaces/other/uploads/upload-1",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
		router.ServeHTTP(recorder, request)
		if (recorder.Code != http.StatusForbidden && recorder.Code != http.StatusNotFound) || !strings.Contains(recorder.Body.String(), `"code"`) {
			t.Fatalf("%s returned %d before canonical authorization", path, recorder.Code)
		}
	}
}

func TestUserSurfaceRoutesListConsoleResourcesAfterWorkspaceAuthorization(t *testing.T) {
	surface := &surfaceStub{}
	router := NewRouter(Dependencies{
		SessionAuth:  routeSessionAuth{},
		Workspace:    accessibleWorkspaceSurface{},
		Subscription: surface,
		Catalog:      surface,
		AIRuns:       surface,
	})
	paths := []string{
		"/api/v1/workspaces/space-1/subscription",
		"/api/v1/workspaces/space-1/catalog/skills?limit=1",
		"/api/v1/workspaces/space-1/ai/runs?limit=1",
	}
	for _, path := range paths {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"items"`) && !strings.Contains(recorder.Body.String(), `"planKey"`) {
			t.Fatalf("%s returned %d body=%s", path, recorder.Code, recorder.Body.String())
		}
	}
}

type inaccessibleWorkspaceSurface struct{}

func (inaccessibleWorkspaceSurface) EnsureWorkspace(string) (workspace.Workspace, error) {
	return workspace.Workspace{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) ListWorkspaces(string, string, int) (workspace.WorkspacePage, error) {
	return workspace.WorkspacePage{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) CreateWorkspace(string, string, string) (workspace.WorkspaceCreation, error) {
	return workspace.WorkspaceCreation{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) GetWorkspace(string, string) (workspace.Workspace, error) {
	return workspace.Workspace{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) RenameWorkspace(string, string, string, string) (workspace.Workspace, error) {
	return workspace.Workspace{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) ListTeamMembers(string, string, string, string, int) (workspace.TeamMembersPage, error) {
	return workspace.TeamMembersPage{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) UpdateTeamMember(string, string, string, string, string) (workspace.TeamMember, error) {
	return workspace.TeamMember{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) RemoveTeamMember(string, string, string, string) error {
	return workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) ListTeamInvitations(string, string, string, int) (workspace.TeamInvitationsPage, error) {
	return workspace.TeamInvitationsPage{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) IssueTeamInvitation(string, string, string, string, string) (workspace.RegistrationInvitation, error) {
	return workspace.RegistrationInvitation{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) RevokeTeamInvitation(string, string, string) error {
	return workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) PreviewTeamInvitation(string) (workspace.WorkspaceInvitationPreview, error) {
	return workspace.WorkspaceInvitationPreview{}, workspace.ErrNotFound
}
func (inaccessibleWorkspaceSurface) AcceptTeamInvitation(string, string, string) (workspace.WorkspaceEntry, error) {
	return workspace.WorkspaceEntry{}, workspace.ErrNotFound
}

type accessibleWorkspaceSurface struct{}

func (accessibleWorkspaceSurface) EnsureWorkspace(string) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (accessibleWorkspaceSurface) ListWorkspaces(string, string, int) (workspace.WorkspacePage, error) {
	return workspace.WorkspacePage{}, nil
}
func (accessibleWorkspaceSurface) CreateWorkspace(string, string, string) (workspace.WorkspaceCreation, error) {
	return workspace.WorkspaceCreation{}, nil
}
func (accessibleWorkspaceSurface) GetWorkspace(_, _ string) (workspace.Workspace, error) {
	return workspace.Workspace{ID: "space-1"}, nil
}
func (accessibleWorkspaceSurface) RenameWorkspace(string, string, string, string) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (accessibleWorkspaceSurface) ListTeamMembers(string, string, string, string, int) (workspace.TeamMembersPage, error) {
	return workspace.TeamMembersPage{}, nil
}
func (accessibleWorkspaceSurface) UpdateTeamMember(string, string, string, string, string) (workspace.TeamMember, error) {
	return workspace.TeamMember{}, nil
}
func (accessibleWorkspaceSurface) RemoveTeamMember(string, string, string, string) error { return nil }
func (accessibleWorkspaceSurface) ListTeamInvitations(string, string, string, int) (workspace.TeamInvitationsPage, error) {
	return workspace.TeamInvitationsPage{}, nil
}
func (accessibleWorkspaceSurface) IssueTeamInvitation(string, string, string, string, string) (workspace.RegistrationInvitation, error) {
	return workspace.RegistrationInvitation{}, nil
}
func (accessibleWorkspaceSurface) RevokeTeamInvitation(string, string, string) error { return nil }
func (accessibleWorkspaceSurface) PreviewTeamInvitation(string) (workspace.WorkspaceInvitationPreview, error) {
	return workspace.WorkspaceInvitationPreview{}, nil
}
func (accessibleWorkspaceSurface) AcceptTeamInvitation(string, string, string) (workspace.WorkspaceEntry, error) {
	return workspace.WorkspaceEntry{}, nil
}

type surfaceStub struct {
	notificationUser, notificationWorkspace string
	runStarts                               int
}

func (*surfaceStub) GetSubscription(context.Context, string, string) (Subscription, error) {
	return Subscription{ID: "subscription-1", WorkspaceID: "space-1", PlanKey: "starter", Status: "active"}, nil
}
func (*surfaceStub) ListPublishedSkills(context.Context, string, string, string, int) (PublishedSkillPage, error) {
	return PublishedSkillPage{Items: []PublishedSkill{{SkillID: "skill-1", Code: "text-generation", VersionID: "skill-version-1", Version: 1}}}, nil
}
func (*surfaceStub) ListAIRuns(context.Context, string, string, string, int) (AIRunPage, error) {
	return AIRunPage{Items: []AIRun{{ID: "run-1", WorkspaceID: "space-1", Status: AIRunStatus("queued")}}}, nil
}

func (s *surfaceStub) ListNotifications(_ context.Context, userID, workspaceID, _ string, _ int) (NotificationPage, error) {
	s.notificationUser, s.notificationWorkspace = userID, workspaceID
	return NotificationPage{Items: []Notification{}, ReadAt: time.Now().UTC()}, nil
}
func (*surfaceStub) MarkNotificationRead(context.Context, string, string, string) (NotificationRead, error) {
	return NotificationRead{ReadAt: time.Now().UTC()}, nil
}
func (s *surfaceStub) StartAIRun(_ context.Context, _ string, request AIRunStartRequest) (AIRun, error) {
	s.runStarts++
	return AIRun{ID: "run-1", WorkspaceID: request.WorkspaceID, Status: AIRunStatus("queued")}, nil
}
func (*surfaceStub) GetAIRun(context.Context, string, string, string) (AIRun, error) {
	return AIRun{ID: "run-1", Status: AIRunStatus("queued")}, nil
}
func (*surfaceStub) ReadCreditUsage(context.Context, string, string, string, string, string, int) (CreditUsage, error) {
	return CreditUsage{}, nil
}
func (*surfaceStub) ReadCredits(context.Context, string, string, string, int) (CreditUsage, error) {
	return CreditUsage{}, nil
}
func (*surfaceStub) GetPublishedSkill(context.Context, string, string, string) (PublishedSkill, error) {
	return PublishedSkill{}, nil
}
func (*surfaceStub) GetPublishedSkillVersion(context.Context, string, string, string) (PublishedSkill, error) {
	return PublishedSkill{}, nil
}
func (*surfaceStub) CreateUpload(context.Context, string, string, UploadInput, string) (Upload, error) {
	return Upload{}, nil
}
func (*surfaceStub) GetUpload(context.Context, string, string, string) (Upload, error) {
	return Upload{}, nil
}
func (*surfaceStub) PutUpload(context.Context, string, string, string, io.Reader) (Upload, error) {
	return Upload{}, nil
}
func (*surfaceStub) CompleteUpload(context.Context, string, string, string) (Upload, error) {
	return Upload{}, nil
}

func (s inaccessibleWorkspaceSurface) SetDefaultWorkspace(userID, workspaceID string) (workspace.Workspace, error) {
	return s.GetWorkspace(userID, workspaceID)
}

func (s accessibleWorkspaceSurface) SetDefaultWorkspace(userID, workspaceID string) (workspace.Workspace, error) {
	return s.GetWorkspace(userID, workspaceID)
}
