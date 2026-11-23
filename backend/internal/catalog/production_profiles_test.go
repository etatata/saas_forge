package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

const baselineProfileJSON = `[{"key":"product-still","name":"商品静物","visual":"product-still-v1","motion":"slow-push-v1","captions":"noto-cjk-v1","audio":"uploaded-narration-v1","rhythm":"marketing-steady-v1","quality":"marketing-facts-v1"}]`

func profileDraft(t *testing.T, profiles string) SkillDraft {
	t.Helper()
	raw, _ := json.Marshal(zhDraft())
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	fields["productionProfiles"] = json.RawMessage(profiles)
	raw, _ = json.Marshal(fields)
	var d SkillDraft
	if e := json.Unmarshal(raw, &d); e != nil {
		t.Fatal(e)
	}
	return d
}
func TestProductionProfileNormalizationPreservesAndRejects(t *testing.T) {
	d, e := normalizeDraft(profileDraft(t, baselineProfileJSON))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(d)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if len(fields["productionProfiles"]) == 0 {
		t.Fatal("normalization discarded production profiles")
	}
	for _, s := range []string{`[]`, `[{"key":"unregistered"}]`, `[{"key":"product-still","name":"商品静物","visual":"exec","motion":"slow-push-v1"}]`} {
		if _, e := normalizeDraft(profileDraft(t, s)); e == nil {
			t.Errorf("unsafe/incomplete profile accepted: %s", s)
		}
	}
}
func TestProductionProfileUnknownJSONIsRejected(t *testing.T) {
	for _, raw := range []string{`[{"key":"product-still","command":"sh"}]`, `[{"key":"product-still","price":10}]`} {
		var d SkillDraft
		if json.Unmarshal([]byte(`{"productionProfiles":`+raw+`}`), &d) == nil {
			t.Fatal("unknown executable or pricing field accepted")
		}
	}
}
func TestProductionProfileVersionStorageAndPublication(t *testing.T) {
	f := newFixture(t)
	a := f.publisher()
	ctx := context.Background()
	f.chain(a, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	old, e := f.svc.CreateSkill(ctx, a, "profile_version", zhDraft())
	if e != nil {
		t.Fatal(e)
	}
	old, e = f.svc.PublishSkill(ctx, a, old.Skill.ID, old.Skill.Revision, old.Latest.ID)
	if e != nil {
		t.Fatal(e)
	}
	next, e := f.svc.SaveSkillDraft(ctx, a, old.Skill.ID, old.Skill.Revision, profileDraft(t, baselineProfileJSON))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(next.Latest)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if len(fields["productionProfiles"]) == 0 {
		t.Fatal("store discarded profiles")
	}
	if _, e = f.db.Exec(`UPDATE platform_skill_versions SET production_profiles=jsonb_set(production_profiles,'{0,name}','"changed"') WHERE id=$1`, next.Latest.ID); e == nil {
		t.Fatal("profile history mutable")
	}
	merchant, wid := f.merchant("profile-reader@example.test")
	if _, err := f.svc.PublishedSkillVersion(ctx, merchant, wid, next.Latest.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("draft visible to merchant", err)
	}
	if current, err := f.svc.PublishedSkill(ctx, merchant, wid, old.Skill.ID); err != nil || current.VersionID != old.Published.ID {
		t.Fatal("draft changed merchant head", err)
	}
	next, e = f.svc.PublishSkill(ctx, a, next.Skill.ID, next.Skill.Revision, next.Latest.ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := f.db.Exec(`UPDATE platform_skill_versions SET production_profiles=jsonb_set(production_profiles,'{0,name}','"changed"') WHERE id=$1`, next.Published.ID); err == nil {
		t.Fatal("published profile mutable")
	}
	prior, e := f.svc.PreviewSkill(ctx, a, old.Skill.ID, old.Published.ID)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ = json.Marshal(prior.Version)
	fields = nil
	_ = json.Unmarshal(raw, &fields)
	if string(fields["productionProfiles"]) != "" {
		t.Fatal("legacy version backfilled")
	}
	if next.Published.ID == old.Published.ID {
		t.Fatal("publication replaced history")
	}
}

func TestProductionProfileDigestAndOwnership(t *testing.T) {
	d := profileDraft(t, baselineProfileJSON)
	normalized, e := normalizeDraft(d)
	if e != nil {
		t.Fatal(e)
	}
	first, e := ProductionProfileDigest(normalized.ProductionProfiles[0])
	if e != nil || len(first) != 64 {
		t.Fatal(first, e)
	}
	d.ProductionProfiles[0].Name = "changed"
	if normalized.ProductionProfiles[0].Name != "商品静物" {
		t.Fatal("normalized version aliases caller")
	}
	p := StaticProductProfile()
	p.Name = "另一名称"
	second, _ := ProductionProfileDigest(p)
	if first == second {
		t.Fatal("content change retained digest")
	}
	p.Motion = "arbitrary-code"
	if _, e = ProductionProfileDigest(p); e == nil {
		t.Fatal("unregistered motion got identity")
	}
}

func TestProductionProfileInvalidPublicationKeepsHead(t *testing.T) {
	m := newAdminMemory()
	svc := adminDomain(m, time.Now())
	v := m.versions[memoryVersionID]
	v.ProductionProfiles = []ProductionProfile{StaticProductProfile()}
	v.ProductionProfiles[0].Motion = "unregistered"
	m.versions[memoryVersionID] = v
	if _, e := svc.PublishSkill(context.Background(), identity.Session{UserID: "admin"}, memorySkillID, "7", memoryVersionID); !errors.Is(e, ErrPublishBlocked) {
		t.Fatal("invalid preset published", e)
	}
	if m.state.PublishedID != nil || m.versions[memoryVersionID].State != "draft" || len(m.publications) != 0 {
		t.Fatal("failed gate changed publication")
	}
}
func TestProductionProfileTemplateReference(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.admin("profile-template@example.test", "catalog.read", "catalog.configure", "skill.publish", "content.read", "content.configure", "content.publish")
	f.chain(a, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	skill, e := f.svc.CreateSkill(ctx, a, "profile_template_skill", profileDraft(t, baselineProfileJSON))
	if e != nil {
		t.Fatal(e)
	}
	skill, e = f.svc.PublishSkill(ctx, a, skill.Skill.ID, skill.Skill.Revision, skill.Latest.ID)
	if e != nil {
		t.Fatal(e)
	}
	key := "product-still"
	draft := ContentDraft{Title: map[string]string{"zh-CN": "静物模板"}, Category: "template", SkillID: skill.Skill.ID, SkillVersionID: skill.Latest.ID, ProductionProfileKey: &key, License: ContentLicense{RightsBasis: "synthetic", EvidenceRef: "evidence:profile", Purposes: []string{"marketing"}, ValidFrom: f.now.Add(-time.Hour), ValidUntil: f.now.Add(time.Hour)}}
	content, e := f.svc.CreateContent(ctx, a, "profile_template", draft)
	if e != nil {
		t.Fatal(e)
	}
	if content.Latest.ProductionProfileKey == nil || *content.Latest.ProductionProfileKey != key {
		t.Fatal("template lost reference")
	}
	if _, e = f.svc.PublishContent(ctx, a, content.ID, content.Revision, content.Latest.ID, "测试发布"); e != nil {
		t.Fatal(e)
	}
	legacy, e := f.svc.CreateSkill(ctx, a, "legacy_template_skill", zhDraft())
	if e != nil {
		t.Fatal(e)
	}
	legacy, e = f.svc.PublishSkill(ctx, a, legacy.Skill.ID, legacy.Skill.Revision, legacy.Latest.ID)
	if e != nil {
		t.Fatal(e)
	}
	draft.SkillID = legacy.Skill.ID
	draft.SkillVersionID = legacy.Latest.ID
	if _, e = f.svc.CreateContent(ctx, a, "invalid_profile_template", draft); !errors.Is(e, identity.ErrInvalid) {
		t.Fatal("reference to different skill profile accepted", e)
	}
	if _, e = f.db.Exec(`UPDATE platform_template_versions SET production_profile_key=NULL WHERE id=$1`, content.Latest.ID); e == nil {
		t.Fatal("template reference mutable")
	}
}
