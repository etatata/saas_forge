package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	adminusecase "saasforge.local/backend/internal/admin/usecase"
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
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || auditor.record.ActorUserID != "admin-1" || provider.key != "replicate" {
		t.Fatalf("status=%d audit=%#v provider=%q", recorder.Code, auditor.record, provider.key)
	}
}

type fakeProvider struct{ key string }

func (f *fakeProvider) ActivateProvider(_ context.Context, key string) error {
	f.key = key
	return nil
}

type fakeAuditor struct{ record adminusecase.AuditRecord }

func (f *fakeAuditor) AppendAudit(_ context.Context, record adminusecase.AuditRecord) error {
	f.record = record
	return nil
}
