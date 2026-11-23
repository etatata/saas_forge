package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Process liveness must not claim domain/database readiness or expose private configuration.
func TestLivenessAndPrivateResponseCache(t *testing.T) {
	w := httptest.NewRecorder()
	NewRouter(t).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/health/live", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API response may be cached")
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "alive" {
		t.Fatalf("liveness status=%q", body.Status)
	}
}

// Unknown routes must return the public error contract, not echo secret-bearing URLs.
func TestUnknownRouteDoesNotEchoCredentials(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/private?token=do-not-expose", nil)
	r.Header.Set("X-Request-ID", "untrusted-id")
	NewRouter(t).ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", w.Code)
	}
	var body struct {
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "NOT_FOUND" || body.RequestID == "" || body.RequestID == "untrusted-id" {
		t.Fatalf("unsafe error envelope: %+v", body)
	}
	if strings.Contains(w.Body.String(), "do-not-expose") {
		t.Fatal("error leaked request URL")
	}
}
