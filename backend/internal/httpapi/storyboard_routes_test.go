package httpapi

import (
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestStoryboardRoutesSaveConflictAndConfirm(t *testing.T) {
	h := newAdminHarness(t)
	token, workspace := h.merchant()
	project := "project-1"
	path := "/api/v1/workspaces/" + workspace.ID + "/projects/" + project + "/storyboard"
	saved := h.call(identity.Merchant, "PUT", path, token, []byte(`{"expectedRevision":"0","content":{"shots":[],"characters":[],"audioTracks":[]}}`))
	if saved.Code != 200 {
		t.Fatalf("save status=%d body=%s", saved.Code, saved.Body.String())
	}
	var result struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &result); err != nil || result.ID == "" || result.Revision != 1 {
		t.Fatalf("save=%s err=%v", saved.Body.String(), err)
	}
	stale := h.call(identity.Merchant, "PUT", path, token, []byte(`{"expectedRevision":"0","content":{"shots":[{"title":"新镜头"}]}}`))
	if stale.Code != 409 {
		t.Fatalf("stale status=%d body=%s", stale.Code, stale.Body.String())
	}
	confirmed := h.call(identity.Merchant, "POST", path+"/"+result.ID+"/confirm", token, []byte(`{}`))
	if confirmed.Code != 204 {
		t.Fatalf("confirm status=%d body=%s", confirmed.Code, confirmed.Body.String())
	}
}
