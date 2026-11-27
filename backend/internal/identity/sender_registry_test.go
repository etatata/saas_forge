package identity

import "testing"

func TestSenderRegistryReplacesPublishedSenderAndRedactsCredentials(t *testing.T) {
	var registry SenderRegistry
	if err := registry.Replace(1, MailConfig{Provider: "resend", From: "robot@example.test", APIKey: "re_secret"}); err != nil {
		t.Fatal(err)
	}
	revision, sender, redacted, ok := registry.Current()
	if !ok || revision != 1 || sender == nil || redacted["api_key"] != "••••••••" {
		t.Fatalf("invalid sender snapshot: %d %T %#v %v", revision, sender, redacted, ok)
	}
	if err := registry.Replace(2, MailConfig{Provider: "smtp", From: "robot@example.test", SMTPHost: "smtp.example.test", SMTPPort: 587, StartTLS: true, Username: "u", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, _, redacted, _ = registry.Current(); redacted["password"] != "••••••••" {
		t.Fatalf("SMTP secret leaked: %#v", redacted)
	}
	if err := registry.Replace(1, MailConfig{Provider: "resend", From: "robot@example.test", APIKey: "old"}); err == nil {
		t.Fatal("stale revision accepted")
	}
}
