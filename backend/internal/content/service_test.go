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
