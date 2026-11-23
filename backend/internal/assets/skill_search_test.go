package assets

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

func TestSkillSearchAndFavoriteDoNotCreateGeneration(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, "catalog-fixture@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, f.db, actor, "marketing_search", "营销视频")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := catalogtest.DraftSkill(ctx, f.db, actor, "marketing_draft", "营销草稿")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.catalog.FavoriteSkill(ctx, f.session, f.wid, skill.SkillID); err != nil {
		t.Fatal(err)
	}
	if err := f.catalog.FavoriteSkill(ctx, f.session, f.wid, draft.SkillID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("unpublished skill was favorited:", err)
	}
	items, err := f.catalog.SearchSkills(ctx, f.session, f.wid, "营销")
	if err != nil || len(items) != 1 || items[0].ID != skill.SkillID || items[0].VersionID != skill.VersionID || !items[0].Favorite {
		t.Fatalf("skill search/favorite wrong: %#v %v", items, err)
	}
}
