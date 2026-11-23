package platformruntime

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUserRouterHealthAndCoreRoutes(t *testing.T) {
	router := NewRouter("user-api")
	for _, path := range []string{"/api/v1/health/live", "/api/v1/health/ready", "/api/v1/credits", "/api/v1/subscriptions"} {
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
}

func TestAdminRouterExposesProviderCatalog(t *testing.T) {
	router := NewRouter("admin-api")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/admin/providers", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("provider route returned %d", recorder.Code)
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
