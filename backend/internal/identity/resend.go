package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

const defaultResendEndpoint = "https://api.resend.com/emails"

// ResendSender delivers plain-text identity messages through Resend's HTTPS API.
// API errors intentionally remain generic so credentials and message contents never enter logs.
type ResendSender struct {
	APIKey   string
	From     string
	Endpoint string
	Client   *http.Client
}

type resendEmail struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
}

func (s *ResendSender) Send(ctx context.Context, message Message) error {
	if strings.TrimSpace(s.APIKey) == "" {
		return errors.New("resend api key is not configured")
	}
	from, err := normalizedSender(s.From)
	if err != nil {
		return ErrInvalid
	}
	to, err := normalizedEmail(message.To)
	if err != nil || strings.ContainsAny(message.Subject, "\r\n") {
		return ErrInvalid
	}
	payload, err := json.Marshal(resendEmail{From: from, To: []string{to}, Subject: message.Subject, Text: message.Text})
	if err != nil {
		return ErrDelivery
	}
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = defaultResendEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return ErrDelivery
	}
	req.Header.Set("Authorization", "Bearer "+s.APIKey)
	req.Header.Set("Content-Type", "application/json")
	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	// Do not mutate a caller's shared client or follow credential-bearing redirects.
	deliveryClient := *client
	deliveryClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if deliveryClient.Timeout == 0 || deliveryClient.Timeout > 20*time.Second {
		deliveryClient.Timeout = 20 * time.Second
	}
	resp, err := deliveryClient.Do(req)
	if err != nil {
		return ErrDelivery
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("resend delivery failed with status %d", resp.StatusCode)
	}
	return nil
}

var _ Sender = (*ResendSender)(nil)

func normalizedSender(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return "", ErrInvalid
	}
	address, err := mail.ParseAddress(value)
	if err != nil {
		return "", ErrInvalid
	}
	if _, err := normalizedEmail(address.Address); err != nil {
		return "", ErrInvalid
	}
	return value, nil
}
