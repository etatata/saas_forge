package admin

import (
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/platformconfig"
)

func TestAIConfigManagementAccess(t *testing.T) {
	service := &adminAuthStub{session: identity.Session{UserID: "admin", IdentityDomain: identity.Admin}}
	router := NewRouter(Dependencies{Auth: service, PlatformConfig: platformconfig.RepositoryManager{Repository: platformconfig.NewRepository(platformconfig.NewRegistry())}})
	const base = "/api/v1/admin/platform-config/ai-openrouter/"
	for _, action := range []string{"draft", "test", "publish", "rollback"} {
		t.Run(action, func(t *testing.T) {
			send := func(csrf, cookie string) int {
				return adminAuthRequest(router, "POST", base+action, "{}", service.Origin(identity.Admin), csrf, cookie).Code
			}
			service.session.Permissions = []string{"platform-config.configure"}
			require.Equal(t, 401, send("test-csrf", "saasforge_session"))
			require.Equal(t, 403, send("", "saasforge_admin_session"))
			service.session.Permissions = []string{"platform-config.read"}
			require.Equal(t, 403, send("test-csrf", "saasforge_admin_session"))
			service.session.Permissions = []string{"platform-config.configure"}
			service.fresh = identity.ErrReauthentication
			require.Equal(t, 403, send("test-csrf", "saasforge_admin_session"))
			service.fresh = nil
		})
	}
	service.session.Permissions = []string{"catalog.read"}
	rec := adminAuthRequest(router, "GET", base+"history", "", service.Origin(identity.Admin), "", "saasforge_admin_session")
	require.Equal(t, 403, rec.Code)
	service.session.Permissions = []string{"platform-config.read"}
	rec = adminAuthRequest(router, "GET", base+"history", "", service.Origin(identity.Admin), "", "saasforge_admin_session")
	require.Equal(t, 200, rec.Code)
}
