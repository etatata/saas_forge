package platformruntime

import (
	"encoding/base64"
	"github.com/gin-gonic/gin"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminAuthRuntimeConfiguration(t *testing.T) {
	t.Setenv("USER_ORIGIN", "https://user.example.test")
	t.Setenv("ADMIN_ORIGIN", "https://admin.example.test")
	t.Setenv("ADMIN_OPERATOR_REF", "local-test-operator")
	for _, key := range []string{"", "incorrect", base64.StdEncoding.EncodeToString([]byte("too short"))} {
		t.Setenv("ADMIN_AUTH_KEY", key)
		if _, err := adminIdentityConfig(nil); err == nil {
			t.Fatal("expected a stable 32-byte encryption key")
		}
	}
	t.Setenv("ADMIN_AUTH_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32))))
	cfg, err := adminIdentityConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Key) != 32 || cfg.UserOrigin != "https://user.example.test" || cfg.AdminOrigin != "https://admin.example.test" || cfg.OperatorRef != "local-test-operator" {
		t.Fatal("the configured audience and operator must reach the identity service")
	}
}

func TestRuntimeRecoveryUsesMinimalDiagnostics(t *testing.T) {
	var loggerOutput strings.Builder
	logger := slog.New(slog.NewJSONHandler(&loggerOutput, nil))
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("GET", "/example?filter=test-query", nil)
	c.Request.Header.Set("X-Test-Context", "private-test-field")
	c.Set("request_id", "request-123")
	reportHTTPPanic(logger)(c, "private-test-detail")
	logged := loggerOutput.String()
	if !strings.Contains(logged, "request-123") || strings.Contains(logged, "private-test") || strings.Contains(logged, "test-query") || recorder.Code != http.StatusInternalServerError {
		t.Fatal("recovery must log request context only and return HTTP 500")
	}
}
