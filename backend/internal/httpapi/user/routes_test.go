package user

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRegisterRequiresIdentityPort(t *testing.T) {
	router := NewRouter(Dependencies{})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", recorder.Code)
	}
}

func TestSetSessionCookieHonorsConfiguredSecureFlag(t *testing.T) {
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	setSessionCookie(context, "session", "token", time.Now().Add(time.Hour), false)
	if cookie := recorder.Header().Get("Set-Cookie"); cookie == "" || containsCookieAttribute(cookie, "Secure") {
		t.Fatalf("expected insecure cookie in development, got %q", cookie)
	}
}

func containsCookieAttribute(value, attribute string) bool {
	for _, part := range strings.Split(value, "; ") {
		if part == attribute {
			return true
		}
	}
	return false
}
