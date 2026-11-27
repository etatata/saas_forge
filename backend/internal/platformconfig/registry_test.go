package platformconfig

import (
	"errors"
	"testing"
)

func TestRegistryValidatesFieldsAndRedactsSecrets(t *testing.T) {
	r := NewRegistry()
	if err := r.Validate("mail", map[string]any{
		"provider": "resend",
		"from":     "noreply@example.test",
		"api_key":  "secret-value",
	}); err != nil {
		t.Fatalf("valid mail config rejected: %v", err)
	}
	if err := r.Validate("mail", map[string]any{"provider": "resend", "from": "x", "unknown": true}); !errors.Is(err, ErrUnknownField) {
		t.Fatalf("unknown field error = %v", err)
	}
	redacted, err := r.Redact("mail", map[string]any{"provider": "resend", "from": "noreply@example.test", "api_key": "secret-value"})
	if err != nil || redacted["api_key"] != "••••••••" {
		t.Fatalf("secret was not redacted: %#v %v", redacted, err)
	}
}

func TestRegistryRejectsBootstrapOnlyFields(t *testing.T) {
	r := NewRegistry()
	err := r.Validate("platform", map[string]any{"database_url": "postgres://secret"})
	if !errors.Is(err, ErrBootstrapOnly) {
		t.Fatalf("bootstrap field error = %v", err)
	}
}

func TestRegistryDefaultsAndSecretProvider(t *testing.T) {
	r := NewRegistry()
	defaults, err := r.Defaults("mail")
	if err != nil || defaults["provider"] != "resend" || defaults["reply_to"] != "" {
		t.Fatalf("unexpected defaults: %#v %v", defaults, err)
	}
	secrets := NewMapSecretProvider(map[string]string{"mail/resend": "api-key"})
	value, err := secrets.Resolve("mail/resend")
	if err != nil || value != "api-key" {
		t.Fatalf("secret provider result = %q %v", value, err)
	}
	if _, err := secrets.Resolve("missing"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("missing secret error = %v", err)
	}
}

