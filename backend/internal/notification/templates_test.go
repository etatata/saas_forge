package notification

import (
	"strings"
	"testing"
)

func TestTemplatesSupportBothLocalesAndFallback(t *testing.T) {
	for _, kind := range []string{"welcome", "receipt", "password-reset", "magic-link", "payment-failed", "ai-completed", "workspace_invitation"} {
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

func TestRenderMessageIncludesInvitationCredential(t *testing.T) {
	template, ok := RenderMessage(Message{Kind: "workspace_invitation", Locale: "zh-CN", Payload: map[string]string{"token": "invite-token"}})
	if !ok || template.Subject == "" || !strings.Contains(template.Body, "invite-token") {
		t.Fatalf("invitation template omitted credential: %#v", template)
	}
}
