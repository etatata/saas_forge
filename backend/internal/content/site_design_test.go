package content

import (
	"testing"
	"time"
)

func validSiteConfig(version int64, key string) SiteDesignConfig {
	return SiteDesignConfig{SiteDesignScope: SiteDesignScope{Environment: "test", ScopeType: "global", ScopeID: "global", Locale: "en-US"}, ThemeKey: "saasforge-default", TemplateKey: "default", Version: version, IdempotencyKey: key}
}

func TestSiteDesignLifecycleAndIdempotency(t *testing.T) {
	service := NewSiteDesignService()
	draft := validSiteConfig(1, "publish-1")
	if _, err := service.SaveDraft(draft); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Publish(draft); err != nil {
		t.Fatal(err)
	}
	repeated, err := service.Publish(draft)
	if err != nil || repeated.Version != 1 {
		t.Fatalf("idempotent publish = %+v, %v", repeated, err)
	}
	public, ok := service.Public(draft.SiteDesignScope)
	if !ok || public.TemplateKey != "default" {
		t.Fatalf("public = %+v, %v", public, ok)
	}
	second := validSiteConfig(2, "publish-2")
	if _, err := service.Publish(second); err != nil {
		t.Fatal(err)
	}
	if audits := service.Audits(); len(audits) < 2 {
		t.Fatalf("expected publish audit history, got %d", len(audits))
	}
	rolled, err := service.Rollback(draft.SiteDesignScope, 1, "admin", "restore", "rollback-1")
	if err != nil || rolled.Status != SiteDesignRolledBack {
		t.Fatalf("rollback = %+v, %v", rolled, err)
	}
	if err := service.Revoke(draft.SiteDesignScope, "admin", "retire", "revoke-1"); err != nil {
		t.Fatal(err)
	}
}

func TestSiteDesignRejectsUnknownKeysAndInvalidPreviewScope(t *testing.T) {
	invalid := validSiteConfig(1, "x")
	invalid.ThemeKey = "user-css"
	if err := ValidateSiteDesign(invalid); err == nil {
		t.Fatal("expected unknown theme to fail")
	}
	scope := SiteDesignScope{Environment: "test", ScopeType: "global", ScopeID: "global", Locale: "en-US"}
	preview, err := IssuePreviewToken(scope, 1, time.Minute, []byte("secret"), time.Unix(100, 0))
	if err != nil || preview.Token == "" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := VerifyPreviewToken(preview.Token, scope, []byte("secret"), time.Unix(120, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyPreviewToken(preview.Token, SiteDesignScope{Environment: "test", ScopeType: "workspace", ScopeID: "other", Locale: "en-US"}, []byte("secret"), time.Unix(120, 0)); err == nil {
		t.Fatal("cross-scope preview should fail")
	}
}

func TestSiteDesignPublicMissingConfigIsSafeToFallback(t *testing.T) {
	service := NewSiteDesignService()
	_, ok := service.Public(SiteDesignScope{Environment: "test", ScopeType: "global", ScopeID: "global", Locale: "zh-CN"})
	if ok {
		t.Fatal("empty config should not be reported as published")
	}
	if err := ValidateSiteDesign(validSiteConfig(1, "fallback")); err != nil {
		t.Fatal(err)
	}
}
