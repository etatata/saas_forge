package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	adminoverview "saasforge.local/backend/internal/admin/overview"
)

func TestOverviewRouteReturnsPermissionScopedReadModel(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "admin-1", true },
		CheckPermission: func(_ context.Context, _, permission string) bool {
			return permission == "user.read"
		},
		Overview: adminoverview.NewService(func(_ context.Context, _ string, permission string) bool {
			return permission == "user.read"
		}),
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/overview", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("cache-control=%q", recorder.Header().Get("Cache-Control"))
	}
	if body := recorder.Body.String(); body == "" || !contains(body, `"sectionKey":"users"`) || contains(body, `"sectionKey":"ai-calls"`) {
		t.Fatalf("body=%s", body)
	}
}

func contains(value, fragment string) bool {
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
}
