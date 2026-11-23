package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

func TestCreativeSkillRoutesSearchAndFavorite(t *testing.T) {
	h := newAdminHarness(t)
	token, workspace := h.merchant()
	admin := h.admin("creative-skill-publisher@example.test", "catalog.read", "catalog.configure", "skill.publish")
	ids, err := catalogtest.PublishSkill(context.Background(), h.db, admin.session.UserID, "marketing_search_http", "营销视频")
	if err != nil {
		t.Fatal(err)
	}
	got := h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+workspace.ID+"/creative-skills?q=营销", token, nil)
	if got.Code != 200 {
		t.Fatalf("search status=%d body=%s", got.Code, got.Body.String())
	}
	var items []struct {
		ID, VersionID, Code string
		Favorite, Available bool
	}
	if err := json.Unmarshal(got.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != ids.SkillID || items[0].VersionID != ids.VersionID || !items[0].Available {
		t.Fatalf("search=%s", got.Body.String())
	}
	favorited := h.call(identity.Merchant, "POST", "/api/v1/workspaces/"+workspace.ID+"/creative-skills/"+ids.SkillID+"/favorite", token, []byte(`{}`))
	if favorited.Code != 204 {
		t.Fatalf("favorite status=%d body=%s", favorited.Code, favorited.Body.String())
	}
	got = h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+workspace.ID+"/creative-skills?q=营销", token, nil)
	if got.Code != 200 || !json.Valid(got.Body.Bytes()) || !containsJSONBool(got.Body.Bytes(), "favorite", true) {
		t.Fatalf("favorited search=%d %s", got.Code, got.Body.String())
	}
}

func containsJSONBool(raw []byte, key string, want bool) bool {
	var values []map[string]any
	if json.Unmarshal(raw, &values) != nil || len(values) == 0 {
		return false
	}
	got, ok := values[0][key].(bool)
	return ok && got == want
}
