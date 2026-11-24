package content

import "testing"

func TestDraftRequiresPublishBeforePublic(t *testing.T) {
	service := NewService()
	if err := service.SaveDraft(Entry{Slug: "home", Locale: "zh-CN", Title: "首页"}); err != nil {
		t.Fatal(err)
	}
	if len(service.Published("zh-CN")) != 0 {
		t.Fatal("draft should not be public")
	}
	if err := service.SubmitReview("zh-CN", "home"); err != nil {
		t.Fatal(err)
	}
	if err := service.Approve("zh-CN", "home"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Publish("zh-CN", "home"); err != nil {
		t.Fatal(err)
	}
	if len(service.Published("zh-CN")) != 1 {
		t.Fatal("published entry should be public")
	}
}

func TestPublishRequiresApprovedDefaultAndAlternateLocales(t *testing.T) {
	service := NewService()
	if err := service.SaveDraft(Entry{Slug: "pricing", Locale: "zh-CN", Title: "定价"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveDraft(Entry{Slug: "pricing", Locale: "en-US", Title: "Pricing"}); err != nil {
		t.Fatal(err)
	}
	if service.ReadyForPublish("pricing", []string{"zh-CN", "en-US"}) {
		t.Fatal("unapproved locales should block publish")
	}
	for _, locale := range []string{"zh-CN", "en-US"} {
		if err := service.SubmitReview(locale, "pricing"); err != nil {
			t.Fatal(err)
		}
		if err := service.Approve(locale, "pricing"); err != nil {
			t.Fatal(err)
		}
	}
	if !service.ReadyForPublish("pricing", []string{"zh-CN", "en-US"}) {
		t.Fatal("approved locales should be publishable")
	}
}
