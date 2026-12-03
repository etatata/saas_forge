package admin

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type contentWorkflowRedFake struct {
	contentPublisherFake
	err error
}

func (f *contentWorkflowRedFake) SaveContentDraft(context.Context, string, string, string, string, map[string]any, map[string]any, string) error {
	return f.err
}

func (f *contentWorkflowRedFake) Review(context.Context, string, string, string, string) error {
	return f.err
}

func (f *contentWorkflowRedFake) PublishKind(context.Context, string, string, []string) error {
	return f.err
}

type contentPublisherFake struct{}

func (contentPublisherFake) Publish(context.Context, string, string) error { return nil }

type contentDirectPublisherFake struct {
	contentPublisherFake
	kind, locale, slug, title string
	body, seo                 map[string]any
	withdrawn                 bool
}

func (f *contentDirectPublisherFake) PublishDirect(_ context.Context, kind, locale, slug, title string, body, seo map[string]any) error {
	f.kind, f.locale, f.slug, f.title, f.body, f.seo = kind, locale, slug, title, body, seo
	return nil
}

func (f *contentDirectPublisherFake) Withdraw(context.Context, string, string, string) error {
	f.withdrawn = true
	return nil
}

func TestContentWorkflowEnforcesDedicatedPermissions(t *testing.T) {
	permissions := map[string]bool{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "content-admin", true },
		CheckPermission: func(_ context.Context, _ string, permission string) bool {
			return permissions[permission]
		},
		Content: &contentWorkflowRedFake{},
	})

	for _, tc := range []struct {
		name, path, body, permission string
	}{
		{"draft", "/api/v1/admin/content/draft", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","title":"指南"}`, "content.configure"},
		{"review", "/api/v1/admin/content/review", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","action":"approve"}`, "content_review"},
		{"publish", "/api/v1/admin/content/publish-localized", `{"kind":"blog_post","slug":"guide","locales":["zh-CN","en-US"]}`, "content.publish"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := adminAuthRequest(router, http.MethodPost, tc.path, tc.body, "", "csrf", "saasforge_admin_session")
			require.Equal(t, http.StatusForbidden, request.Code, "missing %s must be rejected", tc.permission)
		})
	}
}

func TestContentDraftConflictReturnsConflictAndDoesNotPublish(t *testing.T) {
	workflow := &contentWorkflowRedFake{err: errors.New("content entry has changed")}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		Content:       workflow,
	})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/draft", `{"kind":"landing_page","locale":"en-US","slug":"guide","title":"Guide","updatedAt":"2026-11-30T00:00:00Z"}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusConflict, request.Code)
}

func TestContentWithdrawRequiresExplicitConfirmation(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession:     func(string) bool { return true },
		FreshAdminSession: func(context.Context, string, string) bool { return true },
	})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/withdraw", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","confirmed":false}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusBadRequest, request.Code, "an unconfirmed withdrawal must not alter published content")
}

func TestDirectContentPublishDoesNotRequireFreshAdminSession(t *testing.T) {
	direct := &contentDirectPublisherFake{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "content-admin", true },
		CheckPermission: func(_ context.Context, _ string, permission string) bool {
			return permission == "content.publish"
		},
		FreshAdminSession: func(context.Context, string, string) bool { return false },
		Content:           direct,
	})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/publish", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","title":"指南","body":{"markdown":"正文"},"seo":{"title":"指南"}}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusAccepted, request.Code)
	require.Equal(t, "guide", direct.slug)
}

func TestContentWithdrawRequiresFreshAdminSession(t *testing.T) {
	direct := &contentDirectPublisherFake{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "content-admin", true },
		CheckPermission: func(_ context.Context, _ string, permission string) bool {
			return permission == "content.publish"
		},
		FreshAdminSession: func(context.Context, string, string) bool { return false },
		Content:           direct,
	})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/withdraw", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","confirmed":true}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusForbidden, request.Code)
	require.False(t, direct.withdrawn)
}

func TestDirectContentPublishValidatesSEOImageAndPassesCompletePayload(t *testing.T) {
	direct := &contentDirectPublisherFake{}
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "content-admin", true },
		CheckPermission: func(_ context.Context, _ string, permission string) bool {
			return permission == "content.publish"
		},
		FreshAdminSession: func(context.Context, string, string) bool { return true },
		Content:           direct,
	})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/publish", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","title":"指南","body":{"markdown":"正文"},"seo":{"ogImage":"https://outside.example/image.png"}}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusBadRequest, request.Code)
	require.Empty(t, direct.slug)

	request = adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/publish", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","title":"指南","body":{"markdown":"正文"},"seo":{"description":"摘要","ogImage":"/media/guide.png"}}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusAccepted, request.Code)
	require.Equal(t, "blog_post", direct.kind)
	require.Equal(t, "zh-CN", direct.locale)
	require.Equal(t, "guide", direct.slug)
	require.Equal(t, "摘要", direct.seo["description"])
}

func TestLegacyEditorialRoutesRejectBlogAndDocumentation(t *testing.T) {
	router := NewRouter(Dependencies{
		VerifySession: func(string) bool { return true },
		ResolveActor:  func(string) (string, bool) { return "content-admin", true },
		CheckPermission: func(_ context.Context, _ string, _ string) bool {
			return true
		},
		Content: &contentWorkflowRedFake{},
	})
	for _, tc := range []struct {
		name, path, body string
	}{
		{"draft", "/api/v1/admin/content/draft", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","title":"指南"}`},
		{"review", "/api/v1/admin/content/review", `{"kind":"documentation","locale":"en-US","slug":"guide","action":"approve"}`},
		{"publish-localized", "/api/v1/admin/content/publish-localized", `{"kind":"blog_post","slug":"guide","locales":["zh-CN","en-US"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := adminAuthRequest(router, http.MethodPost, tc.path, tc.body, "", "csrf", "saasforge_admin_session")
			require.Equal(t, http.StatusGone, request.Code)
		})
	}
}
