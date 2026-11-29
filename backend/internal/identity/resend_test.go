package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestResendSenderPostsEmailWithBearerAuth(t *testing.T) {
	var gotAuth string
	var got struct {
		From    string   `json:"from"`
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"text"`
	}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		return resendResponse(r, http.StatusOK, `{"id":"re_123"}`), nil
	})}

	sender := &ResendSender{APIKey: "re_test_secret", From: "robot@example.test", Endpoint: "http://resend.test/emails", Client: client}
	err := sender.Send(context.Background(), Message{To: "owner@example.test", Subject: "验证邮箱", Text: "https://merchant.test/verify-email?token=only-recipient"})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer re_test_secret" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if got.From != "robot@example.test" || len(got.To) != 1 || got.To[0] != "owner@example.test" || got.Subject != "验证邮箱" || !strings.Contains(got.Text, "only-recipient") {
		t.Fatalf("unexpected payload: %#v", got)
	}
}

func TestResendSenderAcceptsDisplayNameFromAddress(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var got struct {
			From string `json:"from"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.From != "店映 AI <robot@example.test>" {
			t.Fatalf("unexpected from: %q", got.From)
		}
		return resendResponse(r, http.StatusOK, `{"id":"re_456"}`), nil
	})}

	sender := &ResendSender{APIKey: "re_test_secret", From: "店映 AI <robot@example.test>", Endpoint: "http://resend.test", Client: client}
	if err := sender.Send(context.Background(), Message{To: "owner@example.test", Subject: "subject", Text: "body"}); err != nil {
		t.Fatal(err)
	}
}

func TestResendSenderRejectsNonSuccessWithoutLoggingPayload(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return resendResponse(r, http.StatusUnauthorized, `{"message":"invalid api key"}`), nil
	})}

	sender := &ResendSender{APIKey: "re_test_secret", From: "robot@example.test", Endpoint: "http://resend.test/emails", Client: client}
	err := sender.Send(context.Background(), Message{To: "owner@example.test", Subject: "subject", Text: "secret-body"})
	if err == nil {
		t.Fatal("non-success response accepted")
	}
	if strings.Contains(err.Error(), "re_test_secret") || strings.Contains(err.Error(), "secret-body") {
		t.Fatalf("error leaked secret data: %v", err)
	}
}

func TestConfigUsesResendWhenCompleteAndRejectsPartialConfig(t *testing.T) {
	t.Setenv("IDENTITY_KEY_HEX", strings.Repeat("a", 64))
	t.Setenv("MERCHANT_ORIGIN", "http://localhost:3000")
	t.Setenv("ADMIN_ORIGIN", "http://localhost:3001")
	t.Setenv("SMTP_ADDR", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("RESEND_API_KEY", "re_test_secret")
	t.Setenv("RESEND_FROM_EMAIL", "robot@example.test")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Sender.(*ResendSender); !ok {
		t.Fatalf("expected ResendSender, got %T", cfg.Sender)
	}

	t.Setenv("RESEND_FROM_EMAIL", "")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("partial Resend configuration accepted")
	}
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("RESEND_FROM_EMAIL", "robot@example.test")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("sender-only Resend configuration accepted")
	}
	t.Setenv("RESEND_API_KEY", "re_test_secret")
	t.Setenv("SMTP_ADDR", "mail.example.test:587")
	t.Setenv("SMTP_FROM", "smtp@example.test")
	cfg, err = ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Sender.(*ResendSender); !ok {
		t.Fatalf("Resend did not take precedence: %T", cfg.Sender)
	}
}

func TestResendRejectsRedirectInsteadOfReportingDelivery(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		response := resendResponse(r, http.StatusFound, "")
		response.Header.Set("Location", "/other")
		return response, nil
	})}
	sender := &ResendSender{APIKey: "re_fake", From: "robot@example.test", Endpoint: "http://resend.test/emails", Client: client}
	if err := sender.Send(context.Background(), Message{To: "owner@example.test", Subject: "test", Text: "private"}); err == nil {
		t.Fatal("redirect reported as delivery")
	}
	if requests != 1 {
		t.Fatal("credential-bearing request followed redirect")
	}
}

func TestResendOutboxRetriesProviderFailureAndClearsEnvelopeAfterAcceptance(t *testing.T) {
	s, now := fixture(t)
	seedMerchant(t, s)
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if requests == 1 {
			return resendResponse(r, http.StatusServiceUnavailable, ""), nil
		}
		return resendResponse(r, http.StatusOK, `{"id":"accepted"}`), nil
	})}
	s.cfg.Sender = &ResendSender{APIKey: "re_fake", From: "robot@example.test", Endpoint: "http://resend.test", Client: client}
	ctx := context.Background()
	if err := s.RequestEmail(ctx, Merchant, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ProcessMailBatch(ctx); n != 0 || !errors.Is(err, ErrDelivery) {
		t.Fatalf("failure result %d %v", n, err)
	}
	var state string
	var size, attempts int
	if err := fixtureDB(t, s).QueryRow("SELECT state,attempts,octet_length(encrypted_message) FROM identity_mail_outbox").Scan(&state, &attempts, &size); err != nil {
		t.Fatal(err)
	}
	if state != "pending" || attempts != 1 || size == 0 {
		t.Fatalf("failed request lost retry: %s %d %d", state, attempts, size)
	}
	*now = now.Add(3 * time.Minute)
	if n, err := s.ProcessMailBatch(ctx); n != 1 || err != nil {
		t.Fatalf("retry result %d %v", n, err)
	}
	if err := fixtureDB(t, s).QueryRow("SELECT state,attempts,octet_length(encrypted_message) FROM identity_mail_outbox").Scan(&state, &attempts, &size); err != nil {
		t.Fatal(err)
	}
	if state != "sent" || attempts != 2 || size != 0 || requests != 2 {
		t.Fatalf("unexpected accepted state %s %d %d requests=%d", state, attempts, size, requests)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func resendResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}
