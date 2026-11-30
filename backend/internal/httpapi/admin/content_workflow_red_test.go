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
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/draft", `{"kind":"documentation","locale":"en-US","slug":"guide","title":"Guide","updatedAt":"2026-11-30T00:00:00Z"}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusConflict, request.Code)
}

func TestContentWithdrawRequiresExplicitConfirmation(t *testing.T) {
	router := NewRouter(Dependencies{VerifySession: func(string) bool { return true }})
	request := adminAuthRequest(router, http.MethodPost, "/api/v1/admin/content/withdraw", `{"kind":"blog_post","locale":"zh-CN","slug":"guide","confirmed":false}`, "", "csrf", "saasforge_admin_session")
	require.Equal(t, http.StatusBadRequest, request.Code, "an unconfirmed withdrawal must not alter published content")
}
