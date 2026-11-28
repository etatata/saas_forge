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

func (s *invitedRegistrationStub) RegisterInvited(_ string, _ string, token, key, _ string) (identityusecase.RegistrationResult, error) {
	s.token, s.key = token, key
	return identityusecase.RegistrationResult{UserID: "user-1", WorkspaceID: "workspace-1", EligibilityEventID: "event-1", InitialAllowance: "not_configured"}, nil
}
