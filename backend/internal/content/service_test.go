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

func TestBlogAndDocumentationUseIndependentSingleVersionKeys(t *testing.T) {
	service := NewService()
	if err := service.SaveDraft(Entry{Kind: "blog_post", Slug: "guide", Locale: "zh-CN", Title: "博客"}); err != nil { t.Fatal(err) }
	if err := service.SaveDraft(Entry{Kind: "documentation", Slug: "guide", Locale: "zh-CN", Title: "文档"}); err != nil { t.Fatal(err) }
	if len(service.Entries("zh-CN", "blog_post")) != 1 || len(service.Entries("zh-CN", "documentation")) != 1 { t.Fatal("content types must be isolated") }
}

func TestEditingDraftAfterApprovalRequiresReviewAgain(t *testing.T) {
	service := NewService()
	entry := Entry{Kind: "blog_post", Slug: "guide", Locale: "zh-CN", Title: "旧"}
	if err := service.SaveDraft(entry); err != nil { t.Fatal(err) }
	if err := service.SubmitReview(entry.Locale, entry.Slug); err != nil { t.Fatal(err) }
	if err := service.Approve(entry.Locale, entry.Slug); err != nil { t.Fatal(err) }
	entry.Title = "新"
	if err := service.SaveDraft(entry); err != nil { t.Fatal(err) }
	if service.Entry("zh-CN", "blog_post", "guide").ReviewStatus != "draft" { t.Fatal("editing must clear prior approval") }
}

func TestDirectPublishKeepsLocalesIndependentAndReplacesOneCurrentEntry(t *testing.T) {
	service := NewService()
	zh := Entry{Kind: "blog_post", Slug: "guide", Locale: "zh-CN", Title: "指南", Body: map[string]any{"markdown": "中文"}}
	en := Entry{Kind: "blog_post", Slug: "guide", Locale: "en-US", Title: "Guide", Body: map[string]any{"markdown": "English"}}

	if err := service.PublishDirect(zh); err != nil {
		t.Fatal(err)
	}
	if err := service.PublishDirect(en); err != nil {
		t.Fatal(err)
	}
	zh.Title = "更新后的指南"
	if err := service.PublishDirect(zh); err != nil {
		t.Fatal(err)
	}

	if got := service.Entry("zh-CN", "blog_post", "guide"); got.Title != "更新后的指南" || got.Status != "published" {
		t.Fatalf("zh entry = %#v", got)
	}
	if got := service.Entry("en-US", "blog_post", "guide"); got.Title != "Guide" || got.Status != "published" {
		t.Fatalf("en entry = %#v", got)
	}
	if len(service.Published("zh-CN")) != 1 || len(service.Published("en-US")) != 1 {
		t.Fatal("direct publishing should keep one published entry per locale")
	}
}

func TestDirectPublishArchivesOnlyTheSelectedLocale(t *testing.T) {
	service := NewService()
	for _, locale := range []string{"zh-CN", "en-US"} {
		if err := service.PublishDirect(Entry{Kind: "documentation", Slug: "guide", Locale: locale, Title: locale}); err != nil {
			t.Fatal(err)
		}
	}

	if err := service.Archive("documentation", "zh-CN", "guide"); err != nil {
		t.Fatal(err)
	}
	if len(service.Published("zh-CN")) != 0 || len(service.Published("en-US")) != 1 {
		t.Fatal("archiving one locale should preserve the other locale")
	}
	if got := service.Entry("zh-CN", "documentation", "guide"); got.Status != "archived" {
		t.Fatalf("archived entry status = %q", got.Status)
	}
}
