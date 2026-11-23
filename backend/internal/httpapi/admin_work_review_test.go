package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestAdminWorkReviewRouteRequiresContentReviewPermission(t *testing.T) {
	h := newAdminHarness(t)
	merchant, workspace := h.merchant()
	limited := h.admin("work-review-unprivileged@example.test", "merchant.read")
	reviewer := h.admin("work-review-permitted@example.test", "content_review")
	path := "/api/v1/admin/workspaces/" + workspace.ID + "/works/" + identity.NewID()
	for _, tc := range []struct {
		token, code string
		status      int
	}{
		{"", "UNAUTHENTICATED", 401},
		{merchant, "UNAUTHENTICATED", 401},
		{limited.token, "FORBIDDEN", 403},
		{reviewer.token, "NOT_FOUND", 404},
	} {
		got := h.call(identity.Admin, http.MethodGet, path, tc.token, nil)
		if got.Code != tc.status || errorCode(t, got) != tc.code || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("admin review gate returned %d/%s, want %d/%s", got.Code, errorCode(t, got), tc.status, tc.code)
		}
	}
	raw := []byte(`{"file":{"fileId":"00000000-0000-4000-8000-000000000001","fileVersionId":"00000000-0000-4000-8000-000000000002","sha256":"` + strings.Repeat("a", 64) + `"},"outputResultId":"00000000-0000-4000-8000-000000000003","stream":"manual_review","state":"passed","reasonCode":"POLICY_CONFIRMED","expectedRevision":"0"}`)
	action := identity.NewID()
	if got := h.call(identity.Admin, http.MethodPost, path+"/decisions", reviewer.token, raw, "Idempotency-Key", action, "X-CSRF-Token", "wrong"); got.Code != 403 || errorCode(t, got) != "CSRF_REJECTED" {
		t.Fatalf("operator write skipped CSRF: %d %s", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, http.MethodPost, path+"/decisions", reviewer.token, raw, "Idempotency-Key", action); got.Code != 404 || errorCode(t, got) != "NOT_FOUND" {
		t.Fatalf("operator write did not require an exact existing version: %d %s", got.Code, got.Body.String())
	}
}

func TestAdminWorkAppealRepairRoutesRequireFreshContentReview(t *testing.T) {
	h := newAdminHarness(t)
	merchant, workspace := h.merchant()
	limited := h.admin("appeal-unprivileged@example.test", "merchant.read")
	reviewer := h.admin("appeal-reviewer@example.test", "content_review")
	path := "/api/v1/admin/workspaces/" + workspace.ID + "/works/" + identity.NewID() + "/appeal-repairs"
	body := []byte(`{"appealId":"` + identity.NewID() + `","qualityEventId":"` + identity.NewID() + `","file":{"fileId":"` + identity.NewID() + `","fileVersionId":"` + identity.NewID() + `","sha256":"` + strings.Repeat("a", 64) + `"}}`)
	for _, tc := range []struct {
		token, code string
		status      int
	}{
		{merchant, "UNAUTHENTICATED", 401},
		{limited.token, "FORBIDDEN", 403},
		{reviewer.token, "REAUTHENTICATION_REQUIRED", 403},
	} {
		got := h.call(identity.Admin, http.MethodPost, path, tc.token, body, "Idempotency-Key", identity.NewID())
		if got.Code != tc.status || errorCode(t, got) != tc.code || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("registration gate returned %d/%s, want %d/%s", got.Code, errorCode(t, got), tc.status, tc.code)
		}
	}
	if got := h.call(identity.Admin, http.MethodPost, path, reviewer.token, body, "Idempotency-Key", identity.NewID(), "X-CSRF-Token", "wrong"); got.Code != 403 || errorCode(t, got) != "CSRF_REJECTED" {
		t.Fatalf("registration skipped CSRF: %d %s", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, http.MethodGet, path+"/"+identity.NewID(), reviewer.token, nil); got.Code != 404 || errorCode(t, got) != "NOT_FOUND" {
		t.Fatalf("receipt read did not require exact authorization: %d %s", got.Code, got.Body.String())
	}
	h.stepUp(reviewer)
	if got := h.call(identity.Admin, http.MethodPost, path, reviewer.token, body, "Idempotency-Key", identity.NewID()); got.Code != 404 || errorCode(t, got) != "NOT_FOUND" {
		t.Fatalf("fresh operator write did not require an exact existing source: %d %s", got.Code, got.Body.String())
	}
}

func TestAdminWorkInspectionRouteChecksPermissionsAndExactSource(t *testing.T) {
	h := newAdminHarness(t)
	merchant, workspace := h.merchant()
	limited := h.admin("inspect-unprivileged@example.test", "merchant.read")
	reviewer := h.admin("inspect-reviewer@example.test", "content_review")
	path := "/api/v1/admin/workspaces/" + workspace.ID + "/works/" + identity.NewID() + "/inspections"
	body := []byte(`{"outputResultId":"` + identity.NewID() + `","startMs":0,"endMs":500,"checks":{"product":"passed","captions":"passed","sync":"passed","composition":"passed","sound":"passed","style":"passed"},"file":{"fileId":"` + identity.NewID() + `","fileVersionId":"` + identity.NewID() + `","sha256":"` + strings.Repeat("a", 64) + `"}}`)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, tc := range []struct {
			token, code string
			status      int
		}{
			{merchant, "UNAUTHENTICATED", 401},
			{limited.token, "FORBIDDEN", 403},
			{reviewer.token, "NOT_FOUND", 404},
		} {
			got := h.call(identity.Admin, method, path, tc.token, body, "Idempotency-Key", identity.NewID())
			if got.Code != tc.status || errorCode(t, got) != tc.code || got.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("inspection %s returned %d/%s, want %d/%s", method, got.Code, errorCode(t, got), tc.status, tc.code)
			}
		}
	}
	if got := h.call(identity.Admin, http.MethodPost, path, reviewer.token, body, "Idempotency-Key", identity.NewID(), "X-CSRF-Token", "wrong"); got.Code != 403 || errorCode(t, got) != "CSRF_REJECTED" {
		t.Fatalf("inspection write skipped CSRF: %d %s", got.Code, got.Body.String())
	}
}
