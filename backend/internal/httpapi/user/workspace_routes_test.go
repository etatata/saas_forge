package user

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	identityusecase "saasforge.local/backend/internal/identity/usecase"
	"saasforge.local/backend/internal/workspace"
)

func TestWorkspaceRoutesRequireUserSessionAndCSRF(t *testing.T) {
	service := &workspaceRouteStub{}
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Workspace: service})

	unauthenticated := httptest.NewRecorder()
	router.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, "/api/v1/workspaces", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", unauthenticated.Code)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces", strings.NewReader(`{"name":"New space"}`))
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || service.created != 0 {
		t.Fatalf("missing csrf status=%d creates=%d", response.Code, service.created)
	}
}

func TestCSRFEndpointDoesNotRequireSession(t *testing.T) {
	router := NewRouter(Dependencies{})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("csrf status = %d", response.Code)
	}
	if response.Header().Get("Set-Cookie") == "" || !strings.Contains(response.Header().Get("Set-Cookie"), "HttpOnly") || !strings.Contains(response.Body.String(), "csrfToken") {
		t.Fatalf("csrf response missing token or cookie: headers=%v body=%s", response.Header(), response.Body.String())
	}
}

func TestWorkspaceWriteRejectsUntrustedOriginAndUsesAPIError(t *testing.T) {
	service := &workspaceRouteStub{}
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Workspace: service})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces", strings.NewReader(`{"name":"New space"}`))
	request.Host = "app.example.test"
	request.Header.Set("Origin", "https://evil.example.test")
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	request.Header.Set("Idempotency-Key", "workspace-1")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || service.created != 0 {
		t.Fatalf("origin status=%d creates=%d", response.Code, service.created)
	}
	for _, field := range []string{`"code"`, `"messageKey"`, `"params"`, `"details"`, `"requestId"`} {
		if !strings.Contains(response.Body.String(), field) {
			t.Fatalf("API error omitted %s: %s", field, response.Body.String())
		}
	}
}

func TestInvitationPreviewRequiresCSRF(t *testing.T) {
	router := NewRouter(Dependencies{Workspace: &workspaceRouteStub{}})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/auth/invitations/preview", strings.NewReader(`{"token":"token"}`)))
	if response.Code != http.StatusForbidden {
		t.Fatalf("preview without csrf status = %d", response.Code)
	}
}

func TestWorkspaceRoutesEnforceRBACAndIdempotency(t *testing.T) {
	service := &workspaceRouteStub{inviteErr: workspace.ErrForbidden}
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Workspace: service})

	request := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/space-1/invitations", strings.NewReader(`{"email":"member@example.test","role":"member"}`))
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	request.Header.Set("Idempotency-Key", "invite-1")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || service.invites != 0 {
		t.Fatalf("rbac status=%d invites=%d", response.Code, service.invites)
	}

	service.inviteErr = nil
	newRequest := func() *http.Request {
		retry := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/space-1/invitations", strings.NewReader(`{"email":"member@example.test","role":"member"}`))
		retry.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
		retry.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
		retry.Header.Set("X-CSRF-Token", "csrf-token")
		retry.Header.Set("Idempotency-Key", "invite-1")
		retry.Header.Set("Content-Type", "application/json")
		return retry
	}
	first := httptest.NewRecorder()
	router.ServeHTTP(first, newRequest())
	second := httptest.NewRecorder()
	router.ServeHTTP(second, newRequest())
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated || service.invites != 1 {
		t.Fatalf("idempotent request statuses=%d,%d invites=%d", first.Code, second.Code, service.invites)
	}
}

type routeSessionAuth struct{}

func (routeSessionAuth) AuthenticateSession(_ context.Context, token string) (identityusecase.AuthenticatedSession, error) {
	if token != "session-token" {
		return identityusecase.AuthenticatedSession{}, identityusecase.ErrInvalidCredentials
	}
	return identityusecase.AuthenticatedSession{UserID: "user-1", Email: "owner@example.test", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type workspaceRouteStub struct {
	created   int
	invites   int
	inviteErr error
	receipts  map[string]workspace.RegistrationInvitation
}

func (s *workspaceRouteStub) EnsureWorkspace(string) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (s *workspaceRouteStub) ListWorkspaces(string, string, int) (workspace.WorkspacePage, error) {
	return workspace.WorkspacePage{}, nil
}
func (s *workspaceRouteStub) CreateWorkspace(string, string, string) (workspace.WorkspaceCreation, error) {
	s.created++
	return workspace.WorkspaceCreation{WorkspaceID: "space-1", Name: "New space"}, nil
}
func (s *workspaceRouteStub) GetWorkspace(string, string) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (s *workspaceRouteStub) RenameWorkspace(string, string, string, string) (workspace.Workspace, error) {
	return workspace.Workspace{}, nil
}
func (s *workspaceRouteStub) ListTeamMembers(string, string, string, string, int) (workspace.TeamMembersPage, error) {
	return workspace.TeamMembersPage{}, nil
}
func (s *workspaceRouteStub) UpdateTeamMember(string, string, string, string, string) (workspace.TeamMember, error) {
	return workspace.TeamMember{}, nil
}
func (s *workspaceRouteStub) RemoveTeamMember(string, string, string, string) error { return nil }
func (s *workspaceRouteStub) ListTeamInvitations(string, string, string, int) (workspace.TeamInvitationsPage, error) {
	return workspace.TeamInvitationsPage{}, nil
}
func (s *workspaceRouteStub) IssueTeamInvitation(_, _, _, _, key string) (workspace.RegistrationInvitation, error) {
	if s.inviteErr != nil {
		return workspace.RegistrationInvitation{}, s.inviteErr
	}
	if receipt, ok := s.receipts[key]; ok {
		return receipt, nil
	}
	s.invites++
	receipt := workspace.RegistrationInvitation{ID: "invite-1", ExpiresAt: time.Now().Add(time.Hour)}
	if s.receipts == nil {
		s.receipts = make(map[string]workspace.RegistrationInvitation)
	}
	s.receipts[key] = receipt
	return receipt, nil
}
func (s *workspaceRouteStub) RevokeTeamInvitation(string, string, string) error { return nil }
func (s *workspaceRouteStub) PreviewTeamInvitation(string) (workspace.WorkspaceInvitationPreview, error) {
	return workspace.WorkspaceInvitationPreview{}, nil
}
func (s *workspaceRouteStub) AcceptTeamInvitation(string, string, string) (workspace.WorkspaceEntry, error) {
	return workspace.WorkspaceEntry{}, nil
}

func (s *workspaceRouteStub) SetDefaultWorkspace(userID, workspaceID string) (workspace.Workspace, error) {
	return s.GetWorkspace(userID, workspaceID)
}
