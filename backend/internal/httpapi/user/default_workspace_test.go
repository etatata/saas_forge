package user

import (
	"net/http"
	"net/http/httptest"
	"saasforge.local/backend/internal/workspace"
	"strings"
	"testing"
)

type defaultWorkspaceRoute struct {
	workspaceRouteStub
	writes int
}

func (s *defaultWorkspaceRoute) SetDefaultWorkspace(userID, workspaceID string) (workspace.Workspace, error) {
	s.writes++
	if workspaceID != "22222222-2222-4222-8222-222222222222" {
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	return workspace.Workspace{ID: workspaceID, Role: "member"}, nil
}
func TestDefaultWorkspaceSelectionChecksSessionAndMembership(t *testing.T) {
	const member = "22222222-2222-4222-8222-222222222222"
	const other = "33333333-3333-4333-8333-333333333333"
	for _, tc := range []struct {
		name, session, workspace string
		csrf                     bool
		status, writes           int
	}{
		{"member", "session-token", member, true, 200, 1}, {"other", "session-token", other, true, 404, 1},
		{"revoked", "expired", member, true, 401, 0}, {"no csrf", "session-token", member, false, 403, 0},
		{"invalid", "session-token", "", true, 400, 0},
		{"malformed ID", "session-token", "invalid-id", true, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &defaultWorkspaceRoute{}
			r := NewRouter(Dependencies{Workspace: s, SessionAuth: routeSessionAuth{}})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/default", strings.NewReader(`{"workspaceId":"`+tc.workspace+`"}`))
			req.AddCookie(&http.Cookie{Name: "saasforge_session", Value: tc.session})
			if tc.csrf {
				req.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "test-csrf"})
				req.Header.Set("X-CSRF-Token", "test-csrf")
			}
			out := httptest.NewRecorder()
			r.ServeHTTP(out, req)
			if out.Code != tc.status || s.writes != tc.writes {
				t.Fatalf("status=%d writes=%d", out.Code, s.writes)
			}
			if out.Code == 200 && (!strings.Contains(out.Body.String(), member) || out.Header().Get("Cache-Control") != "no-store") {
				t.Fatal("missing workspace or no-store")
			}
		})
	}
}
