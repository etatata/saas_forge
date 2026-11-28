package platformruntime

import (
	"context"
	"testing"

	"saasforge.local/backend/internal/ai/catalog"
	userapi "saasforge.local/backend/internal/httpapi/user"
)

func TestUserCatalogAdapterListsOnlyActiveCapabilitiesWithStableCursors(t *testing.T) {
	adapter := userCatalogAdapter{catalog: catalog.Catalog{Capabilities: []catalog.Capability{
		{Key: "video-generation", Active: true},
		{Key: "text-generation", Active: true},
		{Key: "disabled", Active: false},
	}}}
	page, err := adapter.ListPublishedSkills(context.Background(), "user-1", "workspace-1", "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Code != "text-generation" || page.NextCursor == nil {
		t.Fatalf("unexpected first catalog page: %#v err=%v", page, err)
	}
	next, err := adapter.ListPublishedSkills(context.Background(), "user-1", "workspace-1", *page.NextCursor, 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].Code != "video-generation" || next.NextCursor != nil {
		t.Fatalf("unexpected second catalog page: %#v err=%v", next, err)
	}
	if _, err := adapter.GetPublishedSkill(context.Background(), "user-1", "workspace-1", "disabled"); err != userapi.ErrSurfaceNotFound {
		t.Fatalf("disabled capability should be hidden, err=%v", err)
	}
}
