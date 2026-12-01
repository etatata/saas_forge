package user

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/content"
)

type publicContentFake struct{}

func (publicContentFake) ListPublishedContent(context.Context, string, string) ([]map[string]any, error) {
	return []map[string]any{{"kind": "blog_post", "locale": "zh-CN", "slug": "guide", "title": "指南"}}, nil
}

func (publicContentFake) GetPublishedContent(context.Context, string, string, string) (map[string]any, error) {
	return map[string]any{"kind": "blog_post", "locale": "zh-CN", "slug": "guide", "title": "指南"}, nil
}

func TestPublicContentRoutesReadPublishedEntries(t *testing.T) {
	router := NewRouter(Dependencies{Content: publicContentFake{}})

	list := httptest.NewRecorder()
	router.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/v1/content?kind=blog_post&locale=zh-CN&status=published", nil))
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), `"slug":"guide"`)

	detail := httptest.NewRecorder()
	router.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/api/v1/content/guide?kind=blog_post&locale=zh-CN&status=published", nil))
	require.Equal(t, http.StatusOK, detail.Code)
	require.Contains(t, detail.Body.String(), `"title":"指南"`)
}

func TestPublicContentRoutesRejectPrivateQueries(t *testing.T) {
	router := NewRouter(Dependencies{Content: publicContentFake{}})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/content?kind=blog_post&locale=zh-CN&status=draft", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

type archivedContentFake struct{}

func (archivedContentFake) ListPublishedContent(context.Context, string, string) ([]map[string]any, error) {
	return nil, nil
}

func (archivedContentFake) GetPublishedContent(context.Context, string, string, string) (map[string]any, error) {
	return nil, errors.Join(content.ErrNotFound, errors.New("archived"))
}

func TestPublicContentRoutesDoNotExposeArchivedEntries(t *testing.T) {
	router := NewRouter(Dependencies{Content: archivedContentFake{}})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/content/guide?kind=documentation&locale=en-US&status=published", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}
