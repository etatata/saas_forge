package httpapi

import (
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestTierPricingHTTPGuardsDraftsAndMarginPublication(t *testing.T) {
	h := newAdminHarness(t)
	reader := h.admin("pricing-reader@example.test", "catalog.read")
	editor := h.admin("pricing-editor@example.test", "catalog.read", "catalog.configure")
	publisher := h.admin("pricing-publisher@example.test", "catalog.read", "catalog.configure", "route.publish", "price.publish")
	base := "/api/v1/admin/catalog"
	payload := []byte(`{"draft":{"capabilityCode":"video.image_to_video","capabilityName":"图生视频","capabilitySpec":{},"tierCode":"standard","tierName":"标准","tierSpec":{"resolution":"720p"},"creditsPerUnit":"20","unit":"second","models":[{"provider":"bailian","model":"wan-test","accountRef":"bailian-m1-cn-beijing","region":"cn-beijing","priority":0,"verificationId":""}]}}`)
	if got := h.call(identity.Admin, "GET", base+"/tiers", "", nil); got.Code != 401 {
		t.Fatal("anonymous", got.Code)
	}
	if got := h.call(identity.Admin, "POST", base+"/tiers", reader.token, payload); got.Code != 403 {
		t.Fatal("reader draft", got.Code, got.Body.String())
	}
	got := h.call(identity.Admin, "POST", base+"/tiers", editor.token, payload)
	if got.Code != 201 {
		t.Fatal("draft", got.Code, got.Body.String())
	}
	var release struct {
		ID           string `json:"id"`
		TierID       string `json:"tierId"`
		CapabilityID string `json:"capabilityId"`
		Revision     string `json:"revision"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &release); err != nil {
		t.Fatal(err)
	}
	publish := base + "/tier-releases/" + release.ID + "/publish"
	body := []byte(`{"expectedRevision":"` + release.Revision + `"}`)
	if got = h.call(identity.Admin, "POST", publish, editor.token, body); got.Code != 403 {
		t.Fatal("editor publish", got.Code)
	}
	if got = h.call(identity.Admin, "POST", publish, publisher.token, body); got.Code != 422 || errorCode(t, got) != "CATALOG_COST_UNVERIFIED" {
		t.Fatal("cost gate", got.Code, got.Body.String())
	}
	if got = h.call(identity.Admin, "GET", base+"/tiers/"+release.TierID+"/releases", reader.token, nil); got.Code != 200 {
		t.Fatal("history", got.Code, got.Body.String())
	}
	proof := []byte(`{"objectKind":"capability","objectId":"` + release.CapabilityID + `","capabilityCode":"video.image_to_video","provider":"bailian","model":"wan-test","accountRef":"bailian-m1-cn-beijing","region":"cn-beijing","requestId":"request-test","externalId":"external-test","inputSpec":{"resolution":"720p"},"outputSpec":{"resolution":"720p"},"recoverySpec":{},"usage":{},"cost":{"currency":"CNY","unit":"second","unitCostCny":"2","source":"verified_rate"},"state":"verified","evidenceRef":"test:http-fixture"}`)
	got = h.call(identity.Admin, "POST", base+"/verifications", editor.token, proof)
	if got.Code != 201 {
		t.Fatal("verification", got.Code, got.Body.String())
	}
	var v struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal(payload, &input); err != nil {
		t.Fatal(err)
	}
	draft := input["draft"].(map[string]any)
	draft["models"].([]any)[0].(map[string]any)["verificationId"] = v.ID
	savedBody, _ := json.Marshal(map[string]any{"expectedRevision": release.Revision, "draft": draft})
	got = h.call(identity.Admin, "POST", base+"/tiers/"+release.TierID+"/versions", editor.token, savedBody)
	if got.Code != 201 {
		t.Fatal("save verified draft", got.Code, got.Body.String())
	}
	if err := json.Unmarshal(got.Body.Bytes(), &release); err != nil {
		t.Fatal(err)
	}
	publish = base + "/tier-releases/" + release.ID + "/publish"
	body = []byte(`{"expectedRevision":"` + release.Revision + `"}`)
	got = h.call(identity.Admin, "POST", publish, publisher.token, body)
	if got.Code != 422 || errorCode(t, got) != "CATALOG_MARGIN_BLOCKED" {
		t.Fatal("margin gate", got.Code, got.Body.String())
	}
	var blocked struct {
		Details struct {
			Check struct {
				Suggested string `json:"suggestedCredits"`
			} `json:"check"`
		} `json:"details"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &blocked); err != nil || blocked.Details.Check.Suggested != "38" {
		t.Fatal("margin details", got.Body.String(), err)
	}
	if got = h.call(identity.Admin, "POST", publish, publisher.token, []byte(`{"expectedRevision":"`+release.Revision+`","exceptionReason":"not authorized"}`)); got.Code != 403 {
		t.Fatal("finance bypass", got.Code, got.Body.String())
	}
	if got = h.call(identity.Admin, "GET", base+"/tiers", reader.token, nil); got.Code != 200 {
		t.Fatal("list", got.Code, got.Body.String())
	}
	if got = h.call(identity.Admin, "POST", base+"/tiers", publisher.token, []byte(`{"draft":{"creditsPerUnit":20}}`)); got.Code != 400 {
		t.Fatal("numeric credits accepted", got.Code)
	}
}
