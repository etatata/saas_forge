package platformruntime

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestUserRouterHealthAndCoreRoutes(t *testing.T) {
	router := NewRouter("user-api")
	for _, path := range []string{"/api/v1/health/live", "/api/v1/subscriptions"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, recorder.Code)
		}
		if recorder.Header().Get("X-Request-ID") == "" || recorder.Header().Get("X-Trace-ID") == "" {
			t.Fatalf("%s did not return request tracing headers", path)
		}
	}
	legacyCredits := httptest.NewRecorder()
	router.ServeHTTP(legacyCredits, httptest.NewRequest(http.MethodGet, "/api/v1/credits", nil))
	if legacyCredits.Code != http.StatusGone {
		t.Fatalf("legacy credits returned %d", legacyCredits.Code)
	}
	legacyAI := httptest.NewRecorder()
	router.ServeHTTP(legacyAI, httptest.NewRequest(http.MethodPost, "/api/v1/ai/runs", nil))
	if legacyAI.Code != http.StatusGone {
		t.Fatalf("legacy AI runs returned %d", legacyAI.Code)
	}
	ready := httptest.NewRecorder()
	router.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil))
	if ready.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready returned %d without a runtime", ready.Code)
	}
}

func TestAdminRouterExposesProviderCatalog(t *testing.T) {
	t.Setenv("ADMIN_SESSION_SECRET", "test-secret")
	router := NewRouter("admin-api")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/providers", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: SignAdminSession("admin-1", "admin", os.Getenv("ADMIN_SESSION_SECRET"))})
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("provider route returned %d", recorder.Code)
	}
}

func TestAdminProviderSwitchRequiresSignedSessionAndCSRF(t *testing.T) {
	t.Setenv("ADMIN_SESSION_SECRET", "test-secret")
	router := NewRouter("admin-api")
	unauthorized := httptest.NewRecorder()
	router.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.Code)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: SignAdminSession("admin-1", "admin", "test-secret")})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf"})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized status = %d", recorder.Code)
	}
}

func TestAdminWriteRejectsHeaderOnlyCSRF(t *testing.T) {
	t.Setenv("ADMIN_SESSION_SECRET", "test-secret")
	request := httptest.NewRequest(http.MethodPost, "/api/v1/admin/providers/replicate/activate", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: SignAdminSession("admin-1", "admin", "test-secret")})
	request.Header.Set("X-CSRF-Token", "csrf")
	recorder := httptest.NewRecorder()
	NewRouter("admin-api").ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("header-only CSRF status = %d", recorder.Code)
	}
}

func TestRouterMetricsCountRequests(t *testing.T) {
	metrics := &Metrics{}
	router := NewRouterWithMetrics("user-api", metrics)
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/health/live", nil))
	if metrics.RequestCount() != 1 {
		t.Fatalf("request count = %d", metrics.RequestCount())
	}
}

func TestRouterReadinessReturnsServiceUnavailableWithoutRuntime(t *testing.T) {
	router := NewRouterWithRuntime("user-api", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("readiness status = %d", recorder.Code)
	}
}

func TestUserRouterAuthenticatesEmailAndOAuthCallbacks(t *testing.T) {
	router := NewRouter("user-api")
	register := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{"email":"user@example.com","password":"password"}`))
	register.Header.Set("Content-Type", "application/json")
	register.Header.Set("Idempotency-Key", "runtime-register-key")
	register.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	register.Header.Set("X-CSRF-Token", "csrf-token")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, register)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("register status = %d", recorder.Code)
	}
	start := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/start?redirect_uri=https%3A%2F%2Fapp.example%2Fcallback&code_verifier=verifier", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, start)
	if recorder.Code != http.StatusOK {
		t.Fatalf("oauth start status = %d", recorder.Code)
	}
}

func TestOAuthCallbackRejectsClientSuppliedEmail(t *testing.T) {
	router := NewRouter("user-api")
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/callback?state=s&redirect_uri=https%3A%2F%2Fapp.example%2Fcallback&code_verifier=v&email=attacker@example.com", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("OAuth callback status = %d", recorder.Code)
	}
}
