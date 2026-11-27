package identity

import (
	"context"
	"errors"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
)

var ErrMailConfig = errors.New("invalid mail provider configuration")

type MailConfig struct {
	Provider string
	From     string
	ReplyTo  string
	Endpoint string
	APIKey   string
	SMTPHost string
	SMTPPort int
	StartTLS bool
	Username string
	Password string
}

func (c MailConfig) Validate() error {
	if _, err := mail.ParseAddress(c.From); err != nil || strings.ContainsAny(c.From, "\r\n") {
		return ErrMailConfig
	}
	switch c.Provider {
	case "resend":
		if c.APIKey == "" {
			return ErrMailConfig
		}
	case "smtp":
		if c.SMTPHost == "" || c.SMTPPort < 1 || c.SMTPPort > 65535 || !c.StartTLS || c.Password == "" {
			return ErrMailConfig
		}
	default:
		return ErrMailConfig
	}
	return nil
}

func (c MailConfig) Redacted() map[string]string {
	result := map[string]string{"provider": c.Provider, "from": c.From, "reply_to": c.ReplyTo}
	if c.APIKey != "" {
		result["api_key"] = "••••••••"
	}
	if c.Password != "" {
		result["password"] = "••••••••"
	}
	return result
}

type SenderRegistry struct {
	mu       sync.RWMutex
	revision int64
	sender   Sender
	config   MailConfig
	probe    func(context.Context, MailConfig) error
}

func (r *SenderRegistry) SetProbe(probe func(context.Context, MailConfig) error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.probe = probe
	r.mu.Unlock()
}

func (r *SenderRegistry) Probe(ctx context.Context) error {
	if r == nil {
		return ErrMailConfig
	}
	r.mu.RLock()
	probe, config := r.probe, r.config
	r.mu.RUnlock()
	if probe == nil {
		return nil
	}
	return probe(ctx, config)
}

func (r *SenderRegistry) TestDelivery(ctx context.Context, recipient string) error {
	if r == nil || recipient == "" {
		return ErrMailConfig
	}
	_, sender, _, ok := r.Current()
	if !ok {
		return ErrMailConfig
	}
	return sender.Send(ctx, Message{To: recipient, Subject: "SaaSForge configuration test", Text: "SaaSForge mail provider test"})
}

func (r *SenderRegistry) Replace(revision int64, config MailConfig) error {
	if r == nil || revision < 1 || config.Validate() != nil {
		return ErrMailConfig
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if revision < r.revision {
		return ErrMailConfig
	}
	var sender Sender
	if config.Provider == "resend" {
		sender = &ResendSender{APIKey: config.APIKey, From: config.From, Endpoint: config.Endpoint}
	} else {
		sender = &SMTPSender{Addr: net.JoinHostPort(config.SMTPHost, formatPort(config.SMTPPort)), From: config.From, Username: config.Username, Password: config.Password}
	}
	r.sender, r.config, r.revision = sender, config, revision
	return nil
}

func (r *SenderRegistry) Current() (int64, Sender, map[string]string, bool) {
	if r == nil {
		return 0, nil, nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.sender == nil {
		return 0, nil, nil, false
	}
	return r.revision, r.sender, r.config.Redacted(), true
}

func formatPort(port int) string { return strconv.Itoa(port) }
