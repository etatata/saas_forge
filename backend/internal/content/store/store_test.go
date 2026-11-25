package store

import (
	"context"
	"testing"

	"saasforge.local/backend/internal/content"
)

func TestStoreRequiresCanonicalContentRepository(t *testing.T) {
	if err := New(nil).SaveDraft(context.Background(), content.Entry{Slug: "home", Locale: "zh-CN", Title: "首页"}, nil, nil); err == nil {
		t.Fatal("expected missing repository error")
	}
}
