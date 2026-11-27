package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminusecase "saasforge.local/backend/internal/admin/usecase"
	"saasforge.local/backend/internal/platformconfig"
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

func TestWriteRouteRequiresConfiguredStepUp(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		StepUp:        func(_, proof string) bool { return proof == "proof" },
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "signed-session"})
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_csrf", Value: "csrf"})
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
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_csrf", Value: "csrf"})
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
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_csrf", Value: "csrf"})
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
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	request.Header.Set("Idempotency-Key", "draft-1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden || !called || len(repo.Audit("mail")) != 0 {
		t.Fatalf("unauthorized configuration write accepted: code=%d body=%s", recorder.Code, recorder.Body.String())
	}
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
