package assets

import (
	"context"
	"dianying.local/backend/internal/identity"
	"testing"
)

func TestMaterialCursorKeepsTiedTimestampsFiltersAndWorkspace(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	raw, input := pngInput(t)
	_ = raw
	for _, name := range []string{"one", "two", "three"} {
		input.Name = name + ".png"
		u, err := f.s.Create(ctx, f.session, f.wid, input, name)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.s.AddTag(ctx, f.session, f.wid, u.ID, "promo"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.Exec("UPDATE upload_sessions SET created_at='2026-11-07T12:00:00Z'"); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	cursor := ""
	for i := 0; i < 3; i++ {
		page, err := f.s.ListPage(ctx, f.session, f.wid, AssetFilter{Tag: "promo", Limit: 1, Cursor: cursor})
		if err != nil || len(page.Items) != 1 || seen[page.Items[0].ID] {
			t.Fatalf("lost/repeated tied item: %#v %v", page, err)
		}
		seen[page.Items[0].ID] = true
		if i < 2 {
			if page.NextCursor == nil {
				t.Fatal("remaining records truncated")
			}
			cursor = *page.NextCursor
		} else if page.NextCursor != nil {
			t.Fatal("unexpected next page")
		}
	}
	if _, err := f.s.ListPage(ctx, f.session, f.wid, AssetFilter{Tag: "different", Cursor: cursor}); err != identity.ErrInvalid {
		t.Fatalf("cursor reused for another filter: %v", err)
	}
	if _, err := f.s.ListPage(ctx, f.session, identity.NewID(), AssetFilter{Tag: "promo", Cursor: cursor}); err != identity.ErrInvalid {
		t.Fatalf("cursor reused for another workspace: %v", err)
	}
	if _, err := f.s.ListPage(ctx, f.session, f.wid, AssetFilter{Cursor: "malformed"}); err != identity.ErrInvalid {
		t.Fatalf("malformed cursor accepted: %v", err)
	}
}
