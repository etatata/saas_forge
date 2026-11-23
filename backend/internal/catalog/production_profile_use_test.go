package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
)

func TestTemplateUseReturnsOnlyExactProfileReference(t *testing.T) {
	memory := &merchantMemory{usable: true, source: facts.TemplateSource{VersionID: "template-version", SkillVersionID: "skill-version"}}
	if err := json.Unmarshal([]byte(`{"productionProfileKey":"product-still"}`), &memory.source); err != nil {
		t.Fatal(err)
	}
	result, err := merchantDomain(memory, time.Now()).UseTemplate(context.Background(), identity.Session{UserID: "merchant", IdentityDomain: identity.Merchant}, "workspace", "template", "template")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if string(fields["productionProfileKey"]) != `"product-still"` || fields["productionProfile"] != nil || result.Generates || result.AppliedSkillVersionID != "skill-version" {
		t.Fatalf("template did not return only exact reference: %s", raw)
	}
}

func TestTemplateProfileUseKeepsOriginalVersionAndRejectsEmergencyStop(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	actor := f.admin("profile-use@example.test", "catalog.read", "catalog.configure", "skill.publish", "content.read", "content.configure", "content.publish")
	f.chain(actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	skill, err := f.svc.CreateSkill(ctx, actor, "profile_use_skill", profileDraft(t, baselineProfileJSON))
	if err != nil {
		t.Fatal(err)
	}
	skill, err = f.svc.PublishSkill(ctx, actor, skill.Skill.ID, skill.Skill.Revision, skill.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldVersion := skill.Published.ID
	key := "product-still"
	content, err := f.svc.CreateContent(ctx, actor, "profile_use_template", ContentDraft{Title: map[string]string{"zh-CN": "静物模板"}, Category: "template", SkillID: skill.Skill.ID, SkillVersionID: oldVersion, ProductionProfileKey: &key, License: ContentLicense{RightsBasis: "synthetic", EvidenceRef: "evidence:profile-use", Purposes: []string{"marketing"}, ValidFrom: f.now.Add(-time.Hour), ValidUntil: f.now.Add(time.Hour)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishContent(ctx, actor, content.ID, content.Revision, content.Latest.ID, "合成测试发布"); err != nil {
		t.Fatal(err)
	}
	newer, err := f.svc.SaveSkillDraft(ctx, actor, skill.Skill.ID, skill.Skill.Revision, profileDraft(t, baselineProfileJSON))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishSkill(ctx, actor, newer.Skill.ID, newer.Skill.Revision, newer.Latest.ID); err != nil {
		t.Fatal(err)
	}
	merchant, wid := f.merchant("profile-use-reader@example.test")
	result, err := f.svc.UseTemplate(ctx, merchant, wid, content.ID, "template")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if result.AppliedSkillVersionID != oldVersion || result.SourceVersionID != content.Latest.ID || string(fields["productionProfileKey"]) != `"product-still"` {
		t.Errorf("template source rebound or key lost: %s", raw)
	}
	var before, after int
	if err = f.db.QueryRow(`SELECT count(*) FROM merchant_explore_actions`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.SetSkillStatus(ctx, actor, skill.Skill.ID, "emergency_stopped", "合成安全停止"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.UseTemplate(ctx, merchant, wid, content.ID, "template"); !errors.Is(err, identity.ErrConflict) {
		t.Error("stopped profile skill still used by template", err)
	}
	if err = f.db.QueryRow(`SELECT count(*) FROM merchant_explore_actions`).Scan(&after); err != nil || after != before {
		t.Fatal("stopped use recorded a new action", before, after, err)
	}
}
