package user

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"saasforge.local/backend/internal/identity/facts"
)

func TestProfileRoutesRequireUserSession(t *testing.T) {
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Profile: &profileRouteStub{}})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("profile without session status = %d", response.Code)
	}
}

func TestProfileRouteReportsMissingProfileCapability(t *testing.T) {
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	request.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"PROFILE_UNAVAILABLE"`) {
		t.Fatalf("missing profile capability status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestProfileRoutesReadAndUpdateProfile(t *testing.T) {
	profile := &profileRouteStub{profile: facts.Profile{UserID: "user-1", Email: "owner@example.test", Revision: "0", UILocale: "zh-CN"}}
	router := NewRouter(Dependencies{SessionAuth: routeSessionAuth{}, Profile: profile})

	read := httptest.NewRecorder()
	readRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	readRequest.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	router.ServeHTTP(read, readRequest)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), `"email":"owner@example.test"`) || profile.readToken != "session-token" {
		t.Fatalf("profile read status=%d body=%s token=%q", read.Code, read.Body.String(), profile.readToken)
	}

	missingCSRF := httptest.NewRecorder()
	missingCSRFRequest := httptest.NewRequest(http.MethodPatch, "/api/v1/auth/profile", strings.NewReader(`{"nickname":"Updated","uiLocale":"zh-CN","expectedRevision":"0"}`))
	missingCSRFRequest.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	router.ServeHTTP(missingCSRF, missingCSRFRequest)
	if missingCSRF.Code != http.StatusForbidden || profile.updated {
		t.Fatalf("profile write without csrf status=%d updated=%v", missingCSRF.Code, profile.updated)
	}

	update := httptest.NewRecorder()
	updateRequest := httptest.NewRequest(http.MethodPatch, "/api/v1/auth/profile", strings.NewReader(`{"nickname":"Updated","uiLocale":"zh-CN","expectedRevision":"0"}`))
	updateRequest.AddCookie(&http.Cookie{Name: "saasforge_session", Value: "session-token"})
	updateRequest.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	updateRequest.Header.Set("X-CSRF-Token", "csrf-token")
	updateRequest.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(update, updateRequest)
	if update.Code != http.StatusOK || !profile.updated || profile.updateToken != "session-token" || profile.input.Nickname != "Updated" {
		t.Fatalf("profile write status=%d body=%s updated=%v token=%q input=%#v", update.Code, update.Body.String(), profile.updated, profile.updateToken, profile.input)
	}
}

type profileRouteStub struct {
	profile     facts.Profile
	input       facts.ProfileInput
	readToken   string
	updateToken string
	updated     bool
}

func (s *profileRouteStub) GetProfile(_ context.Context, token string) (facts.Profile, error) {
	s.readToken = token
	return s.profile, nil
}

func (s *profileRouteStub) UpdateProfile(_ context.Context, token string, input facts.ProfileInput) (facts.Profile, error) {
	s.updateToken, s.input, s.updated = token, input, true
	s.profile.Nickname, s.profile.Revision = input.Nickname, "1"
	return s.profile, nil
}

func (*profileRouteStub) UploadAvatar(context.Context, string, string, io.Reader) (facts.Profile, error) {
	return facts.Profile{}, nil
}

func (*profileRouteStub) ReadAvatar(context.Context, string, string) ([]byte, error) {
	return nil, nil
}
