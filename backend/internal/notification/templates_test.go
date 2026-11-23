package notification

import "testing"

func TestTemplatesSupportBothLocalesAndFallback(t *testing.T) {
	for _, kind := range []string{"welcome", "receipt", "password-reset", "magic-link", "payment-failed", "ai-completed"} {
		for _, locale := range []string{"zh-CN", "en-US"} {
			if template, ok := Render(kind, locale); !ok || template.Subject == "" {
				t.Fatalf("template %s missing for %s", kind, locale)
			}
		}
	}
	if template, ok := Render("welcome", "fr-FR"); !ok || template.Subject == "" {
		t.Fatal("unknown locale should use default template")
	}
}
