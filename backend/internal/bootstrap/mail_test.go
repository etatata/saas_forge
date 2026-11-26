package bootstrap

import "testing"

func TestConfiguredMailRejectsPartialResendConfiguration(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "re_test")
	t.Setenv("RESEND_FROM_EMAIL", "")
	if _, err := configuredMail(); err == nil {
		t.Fatal("partial Resend configuration should fail")
	}
}

func TestConfiguredMailReturnsNilWhenNoProviderConfigured(t *testing.T) {
	for _, name := range []string{"RESEND_API_KEY", "RESEND_FROM_EMAIL", "SMTP_ADDR", "SMTP_FROM"} {
		t.Setenv(name, "")
	}
	sender, err := configuredMail()
	if err != nil {
		t.Fatal(err)
	}
	if sender != nil {
		t.Fatal("mail sender should be nil without an external provider")
	}
}
