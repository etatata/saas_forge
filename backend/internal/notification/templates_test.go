package notification

import "testing"

func TestTemplatesSupportBothLocalesAndFallback(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		if template, ok := Render("welcome", locale); !ok || template.Subject == "" {
			t.Fatalf("welcome template missing for %s", locale)
		}
	}
	if template, ok := Render("welcome", "fr-FR"); !ok || template.Subject == "" {
		t.Fatal("unknown locale should use default template")
	}
}
