package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

func TestMerchantMarketingTaskStatusUsesPersistedWait(t *testing.T) {
	f := marketingConfirmationFixture(t)
	path := f.path + "/status"
	var updatedAt, deadline time.Time
	err := f.h.db.QueryRow(`SELECT t.updated_at,w.expires_at FROM creation_video_tasks t
 JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id AND w.task_revision=t.outcome_revision
 WHERE t.workspace_id=$1 AND t.id=$2`, f.workspace.ID, f.admitted.VideoTaskID).Scan(&updatedAt, &deadline)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{path, "", http.StatusUnauthorized},
		{strings.Replace(path, f.project, identity.NewID(), 1), f.token, http.StatusNotFound},
		{strings.Replace(path, f.workspace.ID, identity.NewID(), 1), f.token, http.StatusNotFound},
		{path + "?task=other", f.token, http.StatusBadRequest},
	} {
		got := f.h.call(identity.Merchant, http.MethodGet, tc.path, tc.token, nil)
		if got.Code != tc.want || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("status access returned %d %s, want %d and private no-store", got.Code, got.Body, tc.want)
		}
	}
	for range 2 {
		got := f.h.call(identity.Merchant, http.MethodGet, path, f.token, nil)
		var out struct {
			VideoTaskID, Status, Revision, WaitKind string
			UpdatedAt, DeadlineAt                   time.Time
		}
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &out) != nil ||
			out.VideoTaskID != f.admitted.VideoTaskID || out.Status != "awaiting_confirmation" ||
			out.Revision != "0" || out.WaitKind != "quote" || !out.UpdatedAt.Equal(updatedAt) || !out.DeadlineAt.Equal(deadline) {
			t.Fatalf("status did not preserve the current task and frozen wait: %d %s", got.Code, got.Body)
		}
	}
}
