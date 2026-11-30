package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/platformconfig"
)

func TestStorageProbeChecksConfigurationPermissionBeforeCallingProvider(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession:   func(string) bool { return true },
		ResolveActor:    func(string) (string, bool) { return "fixture", true },
		StepUp:          func(string, string) bool { return true },
		CheckPermission: func(context.Context, string, string) bool { return false },
		PlatformConfig:  platformconfig.RepositoryManager{Repository: platformconfig.NewRepository(platformconfig.NewRegistry())},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/platform-config/storage/probe", strings.NewReader(`{"revision":1,"reason":"review"}`))
	req.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "fixture"})
	req.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "fixture"})
	req.Header.Set("X-CSRF-Token", "fixture")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	require.Equal(t, http.StatusForbidden, res.Code)
}
