package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"saasforge.local/backend/internal/identity"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnavailableAdminAuthHasTenRegisteredEndpoints(t *testing.T) {
	router := NewRouter(Dependencies{})
	for _, path := range []string{"csrf", "session", "login", "logout", "reauth", "password", "email/request", "email/consume", "activation/start", "activation/complete"} {
		t.Run(path, func(t *testing.T) {
			method := http.MethodPost
			if path == "csrf" || path == "session" {
				method = http.MethodGet
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/admin/auth/"+path, nil))
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Contains(t, rec.Body.String(), `"code":"SERVICE_UNAVAILABLE"`)
			require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
		})
	}
}

type adminAuthStub struct {
	*identity.Service
	session identity.Session
	fresh   error
}

func (s *adminAuthStub) Origin(domain identity.Domain) string {
	if domain == identity.Admin {
		return "https://admin.example.test"
	}
	return ""
}
func (s *adminAuthStub) CSRFToken(domain identity.Domain) string {
	if domain == identity.Admin {
		return "test-csrf"
	}
	return ""
}
func (s *adminAuthStub) ValidCSRF(domain identity.Domain, token string) bool {
	return domain == identity.Admin && token == "test-csrf"
}
func (s *adminAuthStub) Authenticate(_ context.Context, domain identity.Domain, token string) (identity.Session, error) {
	if domain != identity.Admin || token != "test-session" {
		return identity.Session{}, identity.ErrUnauthenticated
	}
	return s.session, nil
}
func (s *adminAuthStub) RequireFresh(context.Context, identity.Session) error { return s.fresh }
func (s *adminAuthStub) Login(_ context.Context, domain identity.Domain, email, password, code, ip string) (identity.Session, string, error) {
	if domain != identity.Admin || email != "admin@example.test" || password != "test-password" || code != "123456" || ip == "" {
		return identity.Session{}, "", identity.ErrUnauthenticated
	}
	return s.session, "test-session", nil
}

func adminAuthRequest(router http.Handler, method, path, body, origin, csrf, sessionCookie string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if sessionCookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "test-session"})
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: csrf})
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestAdminSessionPermissionAndFreshnessApplyToBusinessHandlers(t *testing.T) {
	session := identity.Session{UserID: "admin-1", IdentityDomain: identity.Admin, Permissions: []string{"catalog.read"}}
	service := &adminAuthStub{session: session}
	router := NewRouter(Dependencies{Auth: service})
	origin := service.Origin(identity.Admin)
	rec := adminAuthRequest(router, "GET", "/api/v1/admin/providers", "", origin, "", "saasforge_admin_session")
	require.Equal(t, 200, rec.Code)
	rec = adminAuthRequest(router, "POST", "/api/v1/admin/providers/openrouter/activate", "", origin, "test-csrf", "saasforge_admin_session")
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), `"code":"FORBIDDEN"`)
	service.session.Permissions = []string{"catalog.configure"}
	service.fresh = identity.ErrReauthentication
	rec = adminAuthRequest(router, "POST", "/api/v1/admin/providers/openrouter/activate", "", origin, "test-csrf", "saasforge_admin_session")
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), `"code":"REAUTHENTICATION_REQUIRED"`)
}

func TestAdminHTTPOriginCSRFSessionAndCookieContract(t *testing.T) {
	service := &adminAuthStub{session: identity.Session{UserID: "admin-1", IdentityDomain: identity.Admin, Email: "admin@example.test", ExpiresAt: time.Now().Add(time.Hour)}}
	router := NewRouter(Dependencies{Auth: service, CookieSecure: true})
	origin := service.Origin(identity.Admin)
	const base = "/api/v1/admin/auth"
	const login = `{"email":"admin@example.test","password":"test-password","code":"123456"}`
	rec := adminAuthRequest(router, "POST", base+"/login", login, "https://user.example.test", "test-csrf", "")
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), "ORIGIN_REJECTED")
	rec = adminAuthRequest(router, "POST", base+"/login", login, origin, "unknown-csrf", "")
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), "CSRF_REJECTED")
	req := httptest.NewRequest("GET", base+"/csrf", nil)
	req.Header.Set("Referer", origin+"/en-US/admin/login")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
	require.JSONEq(t, `{"csrfToken":"test-csrf"}`, rec.Body.String())
	for _, body := range []string{`{"email":"admin@example.test","password":"test-password"}`, login} {
		rec = adminAuthRequest(router, "POST", base+"/login", body, origin, "test-csrf", "")
		if body != login {
			require.Equal(t, 401, rec.Code)
			require.Empty(t, rec.Result().Cookies())
			continue
		}
		require.Equal(t, 200, rec.Code)
		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		cookie := cookies[0]
		require.Equal(t, "saasforge_admin_session", cookie.Name)
		require.True(t, cookie.HttpOnly)
		require.True(t, cookie.Secure)
		require.Equal(t, "", cookie.Domain)
		require.Equal(t, "/", cookie.Path)
		require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		require.NotContains(t, rec.Body.String(), cookie.Value)
		require.Contains(t, rec.Body.String(), `"permissions":[]`)
	}
	rec = adminAuthRequest(router, "GET", base+"/session", "", "https://user.example.test", "", "saasforge_admin_session")
	require.Equal(t, 403, rec.Code)
	rec = adminAuthRequest(router, "GET", base+"/session", "", origin, "", "saasforge_session")
	require.Equal(t, 401, rec.Code)
	rec = adminAuthRequest(router, "GET", base+"/session", "", origin, "", "saasforge_admin_session")
	require.Equal(t, 200, rec.Code)
	service.session.IdentityDomain = identity.User
	rec = adminAuthRequest(router, "GET", base+"/session", "", origin, "", "saasforge_admin_session")
	require.Equal(t, 401, rec.Code)
}

func (s *adminAuthStub) Logout(_ context.Context, domain identity.Domain, token string) error {
	if domain != identity.Admin || token != "test-session" {
		return identity.ErrUnauthenticated
	}
	return nil
}
func (s *adminAuthStub) Reauthenticate(_ context.Context, session identity.Session, password, code string) error {
	if session.UserID != s.session.UserID || password != "current" || code != "123456" {
		return identity.ErrUnauthenticated
	}
	return nil
}
func (s *adminAuthStub) ReauthenticateAdminMFA(_ context.Context, session identity.Session, code string) error {
	if session.UserID != s.session.UserID || code != "123456" {
		return identity.ErrUnauthenticated
	}
	return nil
}
func (s *adminAuthStub) ChangePassword(_ context.Context, session identity.Session, current, next string) error {
	if session.UserID != s.session.UserID || current != "current" || next != "new-test-passphrase" {
		return identity.ErrInvalid
	}
	return s.fresh
}
func (s *adminAuthStub) RequestEmail(_ context.Context, domain identity.Domain, email, purpose string, source ...string) error {
	if domain != identity.Admin || email != "unknown@example.test" || purpose != "reset_password" || len(source) != 1 {
		return identity.ErrInvalid
	}
	return nil
}
func (s *adminAuthStub) ConsumeEmail(_ context.Context, domain identity.Domain, purpose, token, password string) error {
	if domain != identity.Admin || purpose != "reset_password" || token != strings.Repeat("x", 32) || password != "new-test-passphrase" {
		return identity.ErrInvalid
	}
	return nil
}
func (s *adminAuthStub) StartAdminActivation(_ context.Context, token string) (identity.AdminActivation, error) {
	if token != strings.Repeat("x", 32) {
		return identity.AdminActivation{}, identity.ErrInvalid
	}
	return identity.AdminActivation{Email: "admin@example.test", Secret: "test-key", URI: "otpauth://example.test"}, nil
}
func (s *adminAuthStub) CompleteAdminActivation(_ context.Context, token, password, code, source string) error {
	if token != strings.Repeat("x", 32) || password != "new-test-passphrase" || code != "123456" || source == "" {
		return identity.ErrInvalid
	}
	return nil
}

func TestAdminAuthMutationResponses(t *testing.T) {
	service := &adminAuthStub{session: identity.Session{UserID: "admin-1", IdentityDomain: identity.Admin}}
	router := NewRouter(Dependencies{Auth: service, CookieSecure: true})
	token := strings.Repeat("x", 32)
	for _, tc := range []struct {
		path, body string
		status     int
		expire     bool
	}{
		{"logout", "", 204, true},
		{"reauth", `{"code":"123456"}`, 204, false},
		{"password", `{"currentPassword":"current","newPassword":"new-test-passphrase"}`, 204, true},
		{"email/request", `{"email":"unknown@example.test","purpose":"reset_password"}`, 202, false},
		{"email/consume", `{"token":"` + token + `","purpose":"reset_password","newPassword":"new-test-passphrase"}`, 204, false},
		{"activation/start", `{"token":"` + token + `"}`, 200, false},
		{"activation/complete", `{"token":"` + token + `","newPassword":"new-test-passphrase","code":"123456"}`, 204, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := adminAuthRequest(router, "POST", "/api/v1/admin/auth/"+tc.path, tc.body, service.Origin(identity.Admin), "test-csrf", "saasforge_admin_session")
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			if tc.path == "activation/start" {
				require.JSONEq(t, `{"email":"admin@example.test","secret":"test-key","otpauthUri":"otpauth://example.test"}`, rec.Body.String())
			} else {
				require.Empty(t, rec.Body.String())
			}
			if tc.expire {
				cookies := rec.Result().Cookies()
				require.Len(t, cookies, 1)
				require.Less(t, cookies[0].MaxAge, 0)
			} else {
				require.Empty(t, rec.Result().Cookies())
			}
		})
	}
}

func TestAdminReauthRejectsPasswordField(t *testing.T) {
	service := &adminAuthStub{session: identity.Session{UserID: "admin-1", IdentityDomain: identity.Admin}}
	router := NewRouter(Dependencies{Auth: service})
	rec := adminAuthRequest(router, "POST", "/api/v1/admin/auth/reauth", `{"password":"current","code":"123456"}`, service.Origin(identity.Admin), "test-csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"code":"INVALID_INPUT"`)
}

func TestAdminSubscriptionReconciliationRequiresFinanceAndStepUp(t *testing.T) {
	service := &adminAuthStub{session: identity.Session{UserID: "finance-admin", IdentityDomain: identity.Admin}}
	audit := &fakeAuditor{}
	router := NewRouter(Dependencies{Auth: service, Auditor: audit})
	request := func() *httptest.ResponseRecorder {
		return adminAuthRequest(router, "POST", "/api/v1/admin/subscriptions/sub-1/reconcile", "", service.Origin(identity.Admin), "test-csrf", "saasforge_admin_session")
	}
	rec := request()
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), "FORBIDDEN")
	require.Empty(t, audit.record.Action)
	service.session.Permissions = []string{"finance.configure"}
	service.fresh = identity.ErrReauthentication
	rec = request()
	require.Equal(t, 403, rec.Code)
	require.Contains(t, rec.Body.String(), "REAUTHENTICATION_REQUIRED")
	require.Empty(t, audit.record.Action)
	service.fresh = nil
	rec = request()
	require.Equal(t, 202, rec.Code)
	require.Equal(t, "subscription.reconcile", audit.record.Action)
	require.Equal(t, "finance-admin", audit.record.ActorUserID)
}

func TestAdminDirectoryRequiresAdminSession(t *testing.T) {
	service := &adminAuthStub{}
	router := NewRouter(Dependencies{Auth: service})
	for _, path := range []string{"/api/v1/admin/admins?limit=20", "/api/v1/admin/admins/00000000-0000-4000-8000-000000000001"} {
		rec := adminAuthRequest(router, "GET", path, "", service.Origin(identity.Admin), "", "")
		require.Equal(t, 401, rec.Code)
		require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
	}
}
