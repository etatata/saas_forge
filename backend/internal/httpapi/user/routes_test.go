package user

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
)

func TestRegisterRequiresIdentityPort(t *testing.T) {
	router := NewRouter(Dependencies{})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", recorder.Code)
	}
}

func TestUserRoutesAcceptSplitIdentityPorts(t *testing.T) {
	registration := &splitRegistration{user: identityusecase.User{ID: "user-1", Email: "owner@example.test"}}
	sessions := &splitSessions{session: identityusecase.Session{ID: "session-1", UserID: "user-1", ExpiresAt: time.Now().Add(time.Hour)}}
	router := NewRouter(Dependencies{Registration: registration, Sessions: sessions})
	registerResponse := httptest.NewRecorder()
	registerRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"owner@example.test","password":"password"}`))
	registerRequest.Header.Set("Idempotency-Key", "split-register-key")
	registerRequest.AddCookie(&http.Cookie{Name: "saasforge_csrf", Value: "csrf-token"})
	registerRequest.Header.Set("X-CSRF-Token", "csrf-token")
	router.ServeHTTP(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated || registration.called != 1 {
		t.Fatalf("split registration port was not used: status=%d calls=%d", registerResponse.Code, registration.called)
	}
	loginResponse := httptest.NewRecorder()
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"owner@example.test","password":"password"}`))
	router.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK || sessions.called != 1 {
		t.Fatalf("split session port was not used: status=%d calls=%d", loginResponse.Code, sessions.called)
	}
}

func TestCheckoutRouteUsesDurablePaymentPort(t *testing.T) {
	payment := &fakePaymentCreator{order: paymentusecase.OrderRecord{ID: "order-1", Status: "pending"}}
	router := NewRouter(Dependencies{Payment: payment})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/checkout", strings.NewReader(`{"workspace_id":"workspace-1","provider":"stripe","idempotency_key":"checkout-1","amount_minor":1200,"currency":"USD"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted || payment.input.IdempotencyKey != "checkout-1" {
		t.Fatalf("checkout status=%d input=%#v", recorder.Code, payment.input)
	}
}

type fakePaymentCreator struct {
	input paymentusecase.OrderInput
	order paymentusecase.OrderRecord
}

func (f *fakePaymentCreator) CreateOrder(_ context.Context, input paymentusecase.OrderInput) (paymentusecase.OrderRecord, error) {
	f.input = input
	return f.order, nil
}

type splitRegistration struct {
	user   identityusecase.User
	called int
}

func (p *splitRegistration) Register(string, string) (identityusecase.User, error) {
	p.called++
	return p.user, nil
}

func (p *splitRegistration) RegisterWithKey(_ string, _ string, _ string, _ string) (identityusecase.User, error) {
	p.called++
	return p.user, nil
}

func (p *splitRegistration) RequestMagicLink(string, time.Time) (string, error) {
	return "token", nil
}

type splitSessions struct {
	session identityusecase.Session
	called  int
}

func (p *splitSessions) Login(string, string, time.Time) (identityusecase.Session, error) {
	p.called++
	return p.session, nil
}

func (p *splitSessions) ConsumeMagicLink(string, time.Time) (identityusecase.Session, error) {
	return p.session, nil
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
