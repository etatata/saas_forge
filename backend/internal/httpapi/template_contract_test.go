package httpapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

func TestAdminTemplateContractsCoverDetailVersionsPublishListingAndConflict(t *testing.T) {
	h := newAdminHarness(t)
	a := h.admin("http-template-contract@example.test", "catalog.read", "catalog.configure", "skill.publish", "content.read", "content.configure", "content.publish")
	if _, e := catalogtest.Publish(context.Background(), h.db, a.session.UserID, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true}); e != nil {
		t.Fatal(e)
	}
	skillInput := []byte(`{"code":"http_template_skill","draft":{"workflow":"marketing_video","capabilities":["video.image_to_video"],"display":{"zh-CN":{"name":"合成模板技能","description":"响应契约验证"}},"inputs":[{"key":"prompt","kind":"text","required":true,"labels":{"zh-CN":"创作提示词"}}],"confirmations":[{"key":"script","labels":{"zh-CN":"确认脚本"}}]}}`)
	got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills", a.token, skillInput)
	var skill skillDetailBody
	if got.Code != 201 || json.Unmarshal(got.Body.Bytes(), &skill) != nil {
		t.Fatal("prepare real template skill", got.Code)
	}
	raw, _ := json.Marshal(map[string]any{"expectedRevision": skill.Skill.Revision, "versionId": skill.Latest.ID})
	if got = h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills/"+skill.Skill.ID+"/publish", a.token, raw); got.Code != 200 {
		t.Fatal("publish template skill", got.Code)
	}
	draft := catalog.ContentDraft{Title: map[string]string{"zh-CN": "合成模板"}, Category: "template", SkillID: skill.Skill.ID, SkillVersionID: skill.Latest.ID, AssetFileIDs: []string{}, License: catalog.ContentLicense{RightsBasis: "synthetic", EvidenceRef: "synthetic:http-template", Purposes: []string{"marketing"}, ValidFrom: h.now.Add(-time.Hour), ValidUntil: h.now.Add(time.Hour)}}
	raw, _ = json.Marshal(map[string]any{"code": "http_template_contract", "draft": draft})
	got = h.call(identity.Admin, "POST", "/api/v1/admin/catalog/templates", a.token, raw)
	var first catalog.ContentDetail
	if got.Code != 201 || json.Unmarshal(got.Body.Bytes(), &first) != nil {
		t.Fatal("create template", got.Code)
	}
	base := "/api/v1/admin/catalog/templates/" + first.ID
	if got = h.call(identity.Admin, "GET", base, a.token, nil); got.Code != 200 {
		t.Fatal("detail", got.Code)
	}
	draft.Title["zh-CN"] = "合成模板第二版"
	raw, _ = json.Marshal(map[string]any{"expectedRevision": first.Revision, "draft": draft})
	got = h.call(identity.Admin, "POST", base+"/versions", a.token, raw)
	var current catalog.ContentDetail
	if got.Code != 201 || json.Unmarshal(got.Body.Bytes(), &current) != nil || current.Latest.ID == first.Latest.ID {
		t.Fatal("save exact version", got.Code)
	}
	raw, _ = json.Marshal(map[string]any{"expectedRevision": first.Revision, "versionId": current.Latest.ID, "reason": "合成旧修订"})
	if got = h.call(identity.Admin, "POST", base+"/publish", a.token, raw); got.Code != 409 {
		t.Fatal("stale publish", got.Code)
	}
	raw, _ = json.Marshal(map[string]any{"expectedRevision": current.Revision, "versionId": current.Latest.ID, "reason": "合成契约验证"})
	got = h.call(identity.Admin, "POST", base+"/publish", a.token, raw)
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &current) != nil {
		t.Fatal("publish exact version", got.Code)
	}
	raw, _ = json.Marshal(map[string]any{"expectedRevision": current.Revision, "listed": false, "sortOrder": 7, "reason": "合成下架"})
	if got = h.call(identity.Admin, "POST", base+"/listing", a.token, raw); got.Code != 200 {
		t.Fatal("listing", got.Code)
	}
	if got = h.call(identity.Admin, "GET", "/api/v1/admin/catalog/templates", a.token, nil); got.Code != 200 {
		t.Fatal("list templates", got.Code)
	}
	reader := h.admin("http-template-contract-reader@example.test", "content.read")
	if got = h.call(identity.Admin, "POST", base+"/listing", reader.token, raw); got.Code != 403 {
		t.Fatal("reader edited listing", got.Code)
	}
}

func TestTemplateContractsPreserveIncompleteDraftsAndHotWindowInstants(t *testing.T) {
	h := newAdminHarness(t)
	a := h.admin("http-incomplete-template@example.test", "content.read", "content.configure", "content.publish", "skill.publish")
	skill, e := catalogtest.PublishSkill(context.Background(), h.db, a.session.UserID, "http_incomplete_skill", "合成模板技能")
	if e != nil {
		t.Fatal(e)
	}
	draft := catalog.ContentDraft{Title: map[string]string{}, Category: "template", SkillID: skill.SkillID, SkillVersionID: skill.VersionID}
	raw, _ := json.Marshal(map[string]any{"code": "http_incomplete_template", "draft": draft})
	got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/templates", a.token, raw)
	var saved catalog.ContentDetail
	if got.Code != 201 || json.Unmarshal(got.Body.Bytes(), &saved) != nil || saved.Latest.License.Purposes != nil {
		t.Fatal("incomplete draft facts changed", got.Code)
	}
	base := "/api/v1/admin/catalog/templates/" + saved.ID
	if got = h.call(identity.Admin, "GET", base, a.token, nil); got.Code != 200 {
		t.Fatal("incomplete draft read", got.Code)
	}
	raw, _ = json.Marshal(map[string]any{"expectedRevision": saved.Revision, "versionId": saved.Latest.ID, "reason": "合成不完整草稿发布"})
	if got = h.call(identity.Admin, "POST", base+"/publish", a.token, raw); got.Code != 422 || errorCode(t, got) != "CATALOG_PUBLISH_BLOCKED" {
		t.Fatal("incomplete license bypassed publication", got.Code)
	}
	start, end := h.now.Add(-time.Hour), h.now.Add(time.Hour)
	draft.Category = "hot"
	draft.Title["zh-CN"] = "合成热榜草稿"
	draft.HotFrom = &start
	draft.HotUntil = &end
	raw, _ = json.Marshal(map[string]any{"code": "http_hot_template", "draft": draft})
	got = h.call(identity.Admin, "POST", "/api/v1/admin/catalog/templates", a.token, raw)
	if got.Code != 201 || json.Unmarshal(got.Body.Bytes(), &saved) != nil || saved.Latest.HotFrom == nil || saved.Latest.HotUntil == nil || !saved.Latest.HotFrom.Equal(start) || !saved.Latest.HotUntil.Equal(end) {
		t.Fatal("hot window instant changed", got.Code)
	}
	if got = h.call(identity.Admin, "GET", "/api/v1/admin/catalog/templates/"+saved.ID, a.token, nil); got.Code != 200 {
		t.Fatal("hot draft read", got.Code)
	}
}
