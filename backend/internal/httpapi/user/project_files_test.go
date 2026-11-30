package user

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProjectFilesAuthenticateAndProtectWrites(t *testing.T) {
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Workspace: &workspaceRouteStub{}})
	for _, tc := range []struct {
		method, path string
		signedIn     bool
		status       int
	}{
		{"GET", "/files", false, 401}, {"POST", "/files/uploads", true, 403}, {"DELETE", "/files/00000000-0000-4000-8000-000000000005", true, 403},
	} {
		req := httptest.NewRequest(tc.method, "/api/v1/workspaces/00000000-0000-4000-8000-000000000001"+tc.path, nil)
		if tc.signedIn {
			req.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s %s returned %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
	}
}
