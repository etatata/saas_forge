package assets

import (
	"context"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/catalogtest"
)

func TestTemplateUseAndReferenceAreSeparateNonGeneratingActions(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, "catalog-fixture@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, f.db, actor, "marketing_control", "营销视频")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := catalogtest.PublishTemplate(ctx, f.db, actor, "template_1", skill.SkillID, skill.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.catalog.FavoriteTemplate(ctx, f.session, f.wid, tpl.TemplateID); err != nil {
		t.Fatal(err)
	}
	use, err := f.catalog.UseTemplate(ctx, f.session, f.wid, tpl.TemplateID, "template")
	if err != nil || use.Action != "template" || use.Generates || use.SourceVersionID == "" || use.AppliedSkillVersionID == "" {
		t.Fatalf("template action invalid: %#v %v", use, err)
	}
	ref, err := f.catalog.UseTemplate(ctx, f.session, f.wid, tpl.TemplateID, "reference")
	if err != nil || ref.Action != "reference" || ref.Generates || ref.SourceVersionID != use.SourceVersionID {
		t.Fatalf("reference action invalid: %#v %v", ref, err)
	}
	// Disabling belongs to task 5.3; the fixture sets the platform status that flow will own.
	if _, err := f.db.Exec(`UPDATE platform_templates SET status='disabled' WHERE id=$1`, tpl.TemplateID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.catalog.UseTemplate(ctx, f.session, f.wid, tpl.TemplateID, "template"); err == nil {
		t.Fatal("disabled template remained usable")
	}
}

func TestExploreFiltersHotWindowAndKeepsUnavailableFavorites(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, "explore-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, f.db, actor, "explore_skill", "探索技能")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Now().UTC().Add(-time.Hour)
	until := time.Now().UTC().Add(time.Hour)
	tpl, err := catalogtest.PublishTemplateWithCategory(ctx, f.db, actor, "explore_template", skill.SkillID, skill.VersionID, "hot", &from, &until)
	if err != nil {
		t.Fatal(err)
	}
	items, err := f.catalog.ListExplore(ctx, f.session, f.wid, "hot", "explore")
	if err != nil || len(items) != 1 || items[0].Category != "hot" || !items[0].Available {
		t.Fatalf("hot listing: %#v %v", items, err)
	}
	if err := f.catalog.FavoriteTemplate(ctx, f.session, f.wid, tpl.TemplateID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE platform_templates SET status='disabled' WHERE id=$1`, tpl.TemplateID); err != nil {
		t.Fatal(err)
	}
	favorites, err := f.catalog.ListTemplateFavorites(ctx, f.session, f.wid)
	if err != nil || len(favorites) != 1 || favorites[0].Available {
		t.Fatalf("unavailable favorite should remain visible: %#v %v", favorites, err)
	}
}
