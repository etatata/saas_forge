package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

func TestMerchantNotificationInboxRequiresCurrentSessionAndSpace(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := "/api/v1/workspaces/" + f.workspace.ID + "/notifications"
	readPath := path + "/" + identity.NewID() + "/read"
	for _, tc := range []struct {
		method, path, token string
		status              int
		headers             []string
	}{
		{http.MethodGet, path, "", 401, nil},
		{http.MethodGet, path, f.token, 403, []string{"Origin", "https://other.invalid"}},
		{http.MethodGet, "/api/v1/workspaces/" + identity.NewID() + "/notifications", f.token, 404, nil},
		{http.MethodGet, path + "?limit=0", f.token, 400, nil},
		{http.MethodGet, path + "?cursor=invalid", f.token, 400, nil},
		{http.MethodGet, path + "?limit=2&limit=3", f.token, 400, nil},
		{http.MethodPost, readPath, f.token, 403, []string{"X-CSRF-Token", "wrong"}},
		{http.MethodPost, readPath, f.token, 404, nil},
	} {
		got := f.h.call(identity.Merchant, tc.method, tc.path, tc.token, nil, tc.headers...)
		if got.Code != tc.status || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s returned %d %s, want %d with private no-store", tc.method, tc.path, got.Code, got.Body, tc.status)
		}
	}
	got := f.h.call(identity.Merchant, http.MethodGet, path, f.token, nil)
	var page struct {
		Items      []json.RawMessage
		ReadAt     time.Time
		NextCursor *string
	}
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &page) != nil || page.Items == nil || len(page.Items) != 0 || page.ReadAt.IsZero() || page.NextCursor != nil {
		t.Fatalf("unexpected empty inbox: %d %s", got.Code, got.Body)
	}
}
