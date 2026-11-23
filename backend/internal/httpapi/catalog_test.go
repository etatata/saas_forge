package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

type skillDetailBody struct {
	Skill struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
	} `json:"skill"`
	Latest struct {
		ID string `json:"id"`
	} `json:"latest"`
}

func TestCatalogConsoleRoutesEnforcePermissionsAndHideDrafts(t *testing.T) {
	h := newAdminHarness(t)
	ctx := context.Background()
	merchantToken, w := h.merchant()
	publisher := h.admin("publisher@example.test", "catalog.read", "catalog.configure", "skill.publish")
	reader := h.admin("reader@example.test", "catalog.read")
	if _, err := catalogtest.Publish(ctx, h.db, publisher.session.UserID, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true}); err != nil {
		t.Fatal(err)
	}
	draft := `{"workflow":"marketing_video","capabilities":["video.image_to_video"],"display":{"zh-CN":{"name":"营销视频","description":"卖点短视频"}},"inputs":[{"key":"prompt","kind":"text","required":true,"labels":{"zh-CN":"创作提示词"}}],"confirmations":[{"key":"script","labels":{"zh-CN":"确认脚本"}}]}`
	create := []byte(`{"code":"marketing_http","draft":` + draft + `}`)

	if got := h.call(identity.Admin, "GET", "/api/v1/admin/catalog/skills", "", nil); got.Code != 401 {
		t.Fatal("anonymous catalog read", got.Code)
	}
	if got := h.call(identity.Admin, "GET", "/api/v1/admin/catalog/skills", merchantToken, nil); got.Code != 401 {
		t.Fatal("merchant cookie entered the console", got.Code)
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills", reader.token, create); got.Code != 403 || errorCode(t, got) != "FORBIDDEN" {
		t.Fatal("catalog.read created a draft", got.Code, got.Body.String())
	}
	got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills", publisher.token, create)
	if got.Code != 201 {
		t.Fatal(got.Code, got.Body.String())
	}
	var created skillDetailBody
	if err := json.Unmarshal(got.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/admin/catalog/skills/" + created.Skill.ID
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/catalog/skills", publisher.token, create); got.Code != 409 || errorCode(t, got) != "CATALOG_CODE_TAKEN" {
		t.Fatal("duplicate code", got.Code, got.Body.String())
	}
	for _, path := range []string{"/api/v1/admin/catalog/skills?q=marketing", base, base + "/versions/" + created.Latest.ID + "/preview", "/api/v1/admin/catalog/skill-options"} {
		if got := h.call(identity.Admin, "GET", path, reader.token, nil); got.Code != 200 {
			t.Fatal("catalog.read must view", path, got.Code, got.Body.String())
		}
	}
	saveDraft := []byte(`{"expectedRevision":"` + created.Skill.Revision + `","draft":` + draft + `}`)
	publish := []byte(`{"expectedRevision":"` + created.Skill.Revision + `","versionId":"` + created.Latest.ID + `"}`)
	if got := h.call(identity.Admin, "POST", base+"/versions", reader.token, saveDraft); got.Code != 403 {
		t.Fatal("catalog.read edited a draft", got.Code)
	}
	if got := h.call(identity.Admin, "POST", base+"/publish", reader.token, publish); got.Code != 403 {
		t.Fatal("catalog.read published", got.Code)
	}

	got = h.call(identity.Admin, "POST", base+"/publish", publisher.token, publish)
	if got.Code != 422 || errorCode(t, got) != "CATALOG_PUBLISH_BLOCKED" {
		t.Fatal("blocked publish", got.Code, got.Body.String())
	}
	var blocked struct {
		Details []struct{ Code, Field string } `json:"details"`
	}
	_ = json.Unmarshal(got.Body.Bytes(), &blocked)
	if len(blocked.Details) != 2 || blocked.Details[0].Code != "route_missing" || blocked.Details[1].Code != "tier_price_missing" || blocked.Details[0].Field != "video.image_to_video" {
		t.Fatalf("blocked publish must list every missing item: %s", got.Body.String())
	}

	merchantBase := "/api/v1/workspaces/" + w.ID + "/catalog"
	for _, path := range []string{merchantBase + "/skills/" + created.Skill.ID, merchantBase + "/skill-versions/" + created.Latest.ID, merchantBase + "/skills/" + identity.NewID(), merchantBase + "/skills/not-a-uuid"} {
		if got := h.call(identity.Merchant, "GET", path, merchantToken, nil); got.Code != 404 || errorCode(t, got) != "NOT_FOUND" {
			t.Fatal("merchant must not learn about unpublished skills", path, got.Code, got.Body.String())
		}
	}
	if got := h.call(identity.Merchant, "GET", merchantBase+"/skills/"+created.Skill.ID, publisher.token, nil); got.Code != 401 {
		t.Fatal("admin cookie read the merchant catalog", got.Code)
	}

	if _, err := catalogtest.Publish(ctx, h.db, publisher.session.UserID, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true}); err != nil {
		t.Fatal(err)
	}
	stale := []byte(`{"expectedRevision":"9","versionId":"` + created.Latest.ID + `"}`)
	if got := h.call(identity.Admin, "POST", base+"/publish", publisher.token, stale); got.Code != 409 || errorCode(t, got) != "CONFLICT" {
		t.Fatal("stale publish", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", base+"/publish", publisher.token, publish); got.Code != 200 {
		t.Fatal("publish", got.Code, got.Body.String())
	}
	got = h.call(identity.Merchant, "GET", merchantBase+"/skills/"+created.Skill.ID, merchantToken, nil)
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"versionId":"`+created.Latest.ID+`"`) {
		t.Fatal("merchant must read the published version", got.Code, got.Body.String())
	}
	if strings.Contains(got.Body.String(), "account") || strings.Contains(got.Body.String(), "credits") {
		t.Fatal("merchant skill view leaked routing or pricing", got.Body.String())
	}
	if got := h.call(identity.Admin, "GET", "/api/v1/admin/catalog/skills", h.adminWithout(t), nil); got.Code != 403 {
		t.Fatal("admin without catalog.read listed skills", got.Code)
	}
}

func (h *adminHarness) adminWithout(t *testing.T) string {
	t.Helper()
	return h.admin("bystander@example.test", "merchant.read").token
}
