package catalog

import (
	"context"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

func TestPublishedVersionsAreImmutableForEveryCatalogObject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	ids := f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, admin, "frozen_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	template := f.template(admin, "frozen_template", created.Skill.ID, published.Published.ID)

	versions := map[string]string{
		"platform_skill_versions":                 published.Published.ID,
		"platform_template_versions":              template,
		"platform_capability_versions":            ids.CapabilityVersionID,
		"platform_capability_tier_versions":       ids.TierVersionID,
		"platform_model_tier_assignment_versions": ids.AssignmentVersionID,
		"platform_route_versions":                 ids.RouteVersionID,
		"platform_tier_price_versions":            ids.PriceVersionID,
	}
	for table, id := range versions {
		for _, statement := range []string{
			`UPDATE ` + table + ` SET created_at=created_at+interval '1 second' WHERE id=$1`,
			`UPDATE ` + table + ` SET state='draft',published_at=NULL,published_by=NULL WHERE id=$1`,
			`DELETE FROM ` + table + ` WHERE id=$1`,
		} {
			if _, err := f.db.Exec(statement, id); err == nil {
				t.Errorf("published row in %s accepted: %s", table, statement)
			}
		}
	}
	if _, err := f.db.Exec(`UPDATE platform_skill_versions SET display='{"zh-CN":{"name":"改名","description":"x"}}' WHERE id=$1`, published.Published.ID); err == nil {
		t.Error("published skill copy was rewritten in place")
	}
	if _, err := f.db.Exec(`DELETE FROM platform_skill_version_capabilities WHERE skill_version_id=$1`, published.Published.ID); err == nil {
		t.Error("published skill capability list changed")
	}
	if _, err := f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) VALUES($1,$2,9)`, published.Published.ID, ids.CapabilityID); err == nil {
		t.Error("capability appended to a published skill version")
	}
	if _, err := f.db.Exec(`UPDATE platform_route_versions SET account_ref='another-account' WHERE id=$1`, ids.RouteVersionID); err == nil {
		t.Error("published route account changed in place")
	}
	if _, err := f.db.Exec(`UPDATE platform_tier_price_versions SET credits_per_unit=1 WHERE id=$1`, ids.PriceVersionID); err == nil {
		t.Error("published tier price changed in place")
	}

	// Drafts are append-only too: edits create new versions, and versions start as drafts.
	saved, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, published.Skill.Revision, zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE platform_skill_versions SET workflow=NULL WHERE id=$1`, saved.Latest.ID); err == nil {
		t.Error("draft content was rewritten in place")
	}
	if _, err := f.db.Exec(`INSERT INTO platform_skill_versions(id,skill_id,version,state,display,inputs,confirmations,created_by,created_at,published_by,published_at) VALUES($1,$2,9,'published','{}','[]','[]',$3,now(),$3,now())`, identity.NewID(), created.Skill.ID, admin.UserID); err == nil {
		t.Error("version inserted directly as published")
	}
	if _, err := f.db.Exec(`UPDATE platform_skills SET code='renamed_skill' WHERE id=$1`, created.Skill.ID); err == nil {
		t.Error("stable skill identifier changed")
	}
	if _, err := f.db.Exec(`DELETE FROM platform_skills WHERE id=$1`, created.Skill.ID); err == nil {
		t.Error("skill identity deleted")
	}
	if _, err := f.db.Exec(`UPDATE platform_catalog_publications SET published_by=NULL`); err == nil {
		t.Error("publication record rewritten")
	}
	if _, err := f.db.Exec(`UPDATE platform_skills SET published_version_id=$2 WHERE id=$1`, created.Skill.ID, saved.Latest.ID); err == nil {
		t.Error("current pointer accepted a draft version")
	}
	other, err := f.svc.CreateSkill(ctx, admin, "other_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE platform_skills SET published_version_id=$2 WHERE id=$1`, other.Skill.ID, published.Published.ID); err == nil {
		t.Error("current pointer accepted another skill's version")
	}
}

func TestTemplateVersionsBindOnlyPublishedSkillVersions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, admin, "bound_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	templateID := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO platform_templates(id,code,created_by,created_at,updated_at) VALUES($1,'spring_template',$2,now(),now())`, templateID, admin.UserID); err != nil {
		t.Fatal(err)
	}
	insert := func(version int, skillID, skillVersionID string) error {
		_, err := f.db.Exec(`INSERT INTO platform_template_versions(id,template_id,version,title,skill_id,skill_version_id,created_by,created_at) VALUES($1,$2,$3,'{"zh-CN":"春季上新"}',$4,$5,$6,now())`, identity.NewID(), templateID, version, skillID, skillVersionID, admin.UserID)
		return err
	}
	if err := insert(1, created.Skill.ID, created.Latest.ID); err == nil {
		t.Fatal("template bound a draft skill version")
	}
	published, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.svc.CreateSkill(ctx, admin, "other_bound", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	if err := insert(1, other.Skill.ID, published.Published.ID); err == nil {
		t.Fatal("template bound a version under a different skill")
	}
	if err := insert(1, created.Skill.ID, published.Published.ID); err != nil {
		t.Fatal("template must bind a published skill version:", err)
	}
	if _, err := f.db.Exec(`UPDATE platform_template_versions SET skill_version_state='draft' WHERE template_id=$1`, templateID); err == nil {
		t.Fatal("template binding state flag changed")
	}
}

func (f *fixture) template(actor identity.Session, code, skillID, skillVersionID string) string {
	f.t.Helper()
	ids, err := catalogtest.PublishTemplate(context.Background(), f.db, actor.UserID, code, skillID, skillVersionID)
	if err != nil {
		f.t.Fatal(err)
	}
	return ids.VersionID
}
