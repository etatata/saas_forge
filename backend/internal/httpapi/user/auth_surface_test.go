package user

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func TestAuthSurfaceSupportsSessionSecurityAndEmailFlows(t *testing.T) {
	security := &authSecurityStub{}
	email := &authEmailStub{}
	sessions := &splitSessions{session: identityusecase.Session{ID: "session-1", UserID: "user-1", ExpiresAt: time.Now().Add(time.Hour)}}
	router := NewRouter(Dependencies{Sessions: sessions, SessionAuth: routeSessionAuth{}, Security: security, Email: email})

	logout := authMutationRequest(http.MethodPost, "/api/v1/auth/logout", ``)
	router.ServeHTTP(logout.recorder, logout.request)
	if logout.recorder.Code != http.StatusNoContent || security.logoutToken != "session-token" {
		t.Fatalf("logout status=%d token=%q", logout.recorder.Code, security.logoutToken)
	}

	reauth := authMutationRequest(http.MethodPost, "/api/v1/auth/reauth", `{"password":"current-pass"}`)
	router.ServeHTTP(reauth.recorder, reauth.request)
	if reauth.recorder.Code != http.StatusNoContent || security.reauthToken != "session-token" {
		t.Fatalf("reauth status=%d token=%q", reauth.recorder.Code, security.reauthToken)
	}

	request := authMutationRequest(http.MethodPost, "/api/v1/auth/email/request", `{"email":"user@example.test","purpose":"reset_password"}`)
	router.ServeHTTP(request.recorder, request.request)
	if request.recorder.Code != http.StatusAccepted || email.requested != "reset_password" {
		t.Fatalf("email request status=%d purpose=%q", request.recorder.Code, email.requested)
	}

	consume := authMutationRequest(http.MethodPost, "/api/v1/auth/email/consume", `{"token":"token-token-token-token-token-token","purpose":"verify_email"}`)
	router.ServeHTTP(consume.recorder, consume.request)
	if consume.recorder.Code != http.StatusNoContent || email.consumed != "verify_email" {
		t.Fatalf("email consume status=%d purpose=%q", consume.recorder.Code, email.consumed)
	}
}

func TestAuthSurfaceUsesInvitedRegistrationPortWhenTokenIsPresent(t *testing.T) {
	registration := &invitedRegistrationStub{}
	router := NewRouter(Dependencies{InvitedRegistration: registration})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"invite@example.test","password":"a-test-password","token":"invite-token"}`))
	request.Header.Set("Idempotency-Key", "register-key")
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated || registration.key != "register-key" || registration.token != "invite-token" {
		t.Fatalf("registration status=%d key=%q token=%q", recorder.Code, registration.key, registration.token)
	}
}

func TestAuthSurfaceProtectsPublicRegistrationWithCSRFAndIdempotency(t *testing.T) {
	registration := &publicRegistrationStub{user: identityusecase.User{ID: "user-1", Email: "public@example.test"}}
	router := NewRouter(Dependencies{Registration: registration})

	missingHeaders := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"public@example.test","password":"a-test-password"}`))
	router.ServeHTTP(missingHeaders, request)
	if missingHeaders.Code != http.StatusBadRequest || registration.called != 0 {
		t.Fatalf("missing registration protections status=%d calls=%d", missingHeaders.Code, registration.called)
	}
	csrfMissing := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"public@example.test","password":"a-test-password"}`))
	csrfMissing.Header.Set("Idempotency-Key", "public-key")
	csrfResponse := httptest.NewRecorder()
	router.ServeHTTP(csrfResponse, csrfMissing)
	if csrfResponse.Code != http.StatusForbidden || registration.called != 0 {
		t.Fatalf("missing csrf protection status=%d calls=%d", csrfResponse.Code, registration.called)
	}

	protected := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"public@example.test","password":"a-test-password"}`))
	protected.Header.Set("Idempotency-Key", "public-key")
	protected.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	protected.Header.Set("X-CSRF-Token", "csrf-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, protected)
	if response.Code != http.StatusCreated || registration.key != "public-key" || registration.called != 1 {
		t.Fatalf("protected registration status=%d key=%q calls=%d", response.Code, registration.key, registration.called)
	}
}

func TestAuthSurfaceAcceptsConfiguredOriginThroughBackendProxy(t *testing.T) {
	registration := &publicRegistrationStub{user: identityusecase.User{ID: "user-1", Email: "public@example.test"}}
	router := NewRouter(Dependencies{Registration: registration, TrustedOrigin: "http://localhost:3000"})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"public@example.test","password":"a-test-password"}`))
	request.Host = "127.0.0.1:8080"
	request.Header.Set("Origin", "http://localhost:3000")
	request.Header.Set("Idempotency-Key", "proxy-key")
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || registration.called != 1 {
		t.Fatalf("proxied registration status=%d calls=%d body=%s", response.Code, registration.called, response.Body.String())
	}
}

func TestAuthSurfaceRequiresInvitationInInviteMode(t *testing.T) {
	router := NewRouter(Dependencies{RegistrationPolicy: "invite", Registration: &publicRegistrationStub{}})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"public@example.test","password":"a-test-password"}`))
	request.Header.Set("Idempotency-Key", "invite-key")
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "REGISTRATION_INVITE_REQUIRED") {
		t.Fatalf("invite mode accepted public registration: status=%d body=%s", response.Code, response.Body.String())
	}
}

type authMutation struct {
	request  *http.Request
	recorder *httptest.ResponseRecorder
}

func authMutationRequest(method, path, body string) authMutation {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	request.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	request.Header.Set("Content-Type", "application/json")
	return authMutation{request: request, recorder: httptest.NewRecorder()}
}

type authSecurityStub struct {
	logoutToken string
	reauthToken string
}

func (s *authSecurityStub) Logout(token string) error {
	s.logoutToken = token
	return nil
}

func (s *authSecurityStub) Reauthenticate(token, _ string, _ time.Time) error {
	s.reauthToken = token
	return nil
}

func (*authSecurityStub) ChangePassword(string, string, string, time.Time) error { return nil }

type authEmailStub struct {
	requested string
	consumed  string
}

func (s *authEmailStub) RequestEmail(_ string, purpose string, _ time.Time) error {
	s.requested = purpose
	return nil
}

func (s *authEmailStub) ConsumeEmail(_ string, purpose, _ string, _ time.Time) error {
	s.consumed = purpose
	return nil
}

type invitedRegistrationStub struct {
	key   string
	token string
}

type publicRegistrationStub struct {
	user   identityusecase.User
	key    string
	called int
}

func (s *publicRegistrationStub) Register(string, string) (identityusecase.User, error) {
	s.called++
	return s.user, nil
}

func (s *publicRegistrationStub) RegisterWithKey(_ string, _ string, key, _ string) (identityusecase.User, error) {
	s.called++
	s.key = key
	return s.user, nil
}

func (s *publicRegistrationStub) RequestMagicLink(string, time.Time) (string, error) {
	return "token", nil
}

func (s *invitedRegistrationStub) RegisterInvited(_ string, _ string, token, key, _ string) (identityusecase.RegistrationResult, error) {
	s.token, s.key = token, key
	return identityusecase.RegistrationResult{UserID: "user-1", WorkspaceID: "workspace-1", EligibilityEventID: "event-1", InitialAllowance: "not_configured"}, nil
}
