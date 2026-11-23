package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/ops"
)

func TestOperationalCreditHTTPRequiresCurrentAdminPermissionAndReauth(t *testing.T) {
	h := newAdminHarness(t)
	merchant, w := h.merchant()
	writer := h.admin("credits-writer@example.test", "credits.read", "credits.adjust")
	reader := h.admin("credits-reader@example.test", "credits.read")
	path := "/api/v1/admin/credit-adjustments"
	list := path + "?workspaceId=" + w.ID
	in := ops.CreditInput{WorkspaceID: w.ID, BusinessRef: "synthetic:http-trial", Kind: "trial", Credits: "300", Reason: "合成试用批准", EvidenceRef: "approval:http-test"}
	raw, _ := json.Marshal(in)
	for _, tt := range []struct {
		token  string
		status int
		code   string
	}{{"", 401, "UNAUTHENTICATED"}, {merchant, 401, "UNAUTHENTICATED"}, {reader.token, 403, "FORBIDDEN"}, {writer.token, 403, "REAUTHENTICATION_REQUIRED"}} {
		out := h.call(identity.Admin, "POST", path, tt.token, raw)
		if out.Code != tt.status || errorCode(t, out) != tt.code {
			t.Fatal(tt.status, tt.code, out.Code, out.Body.String())
		}
	}
	h.stepUp(writer)
	out := h.call(identity.Admin, "POST", path, writer.token, raw)
	var first ops.CreditReceipt
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &first) != nil || first.Posting.Credits != "300" {
		t.Fatal(out.Code, out.Body.String())
	}
	out = h.call(identity.Admin, "POST", path, writer.token, raw)
	var again ops.CreditReceipt
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &again) != nil || again.ID != first.ID {
		t.Fatal("HTTP retry posted again", out.Code, out.Body.String())
	}
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:http-debit", "adjustment", "-60", first.Posting.LotID
	raw, _ = json.Marshal(in)
	out = h.call(identity.Admin, "POST", path, writer.token, raw)
	if out.Code != 200 || !strings.Contains(out.Body.String(), `"credits":"-60"`) {
		t.Fatal(out.Code, out.Body.String())
	}
	out = h.call(identity.Admin, "GET", list, reader.token, nil)
	var page ops.CreditPage
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &page) != nil || len(page.Items) != 2 || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(out.Code, out.Body.String())
	}
	out = h.call(identity.Admin, "GET", path+"/available-sources?workspaceId="+w.ID, reader.token, nil)
	var sources ops.CreditSourcePage
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &sources) != nil || len(sources.Items) != 1 || sources.Items[0].AvailableCredits != "240" {
		t.Fatal(out.Code, out.Body.String())
	}
	if out := h.call(identity.Admin, "POST", path, writer.token, raw, "X-CSRF-Token", "wrong"); out.Code != 403 || errorCode(t, out) != "CSRF_REJECTED" {
		t.Fatal("CSRF", out.Code)
	}
	if out := h.call(identity.Admin, "POST", path, writer.token, raw, "Origin", "https://merchant.test"); out.Code != 403 || errorCode(t, out) != "ORIGIN_REJECTED" {
		t.Fatal("origin", out.Code)
	}
	in.BusinessRef, in.Credits = "synthetic:http-too-much", "-241"
	raw, _ = json.Marshal(in)
	out = h.call(identity.Admin, "POST", path, writer.token, raw)
	if out.Code != 409 || errorCode(t, out) != "INSUFFICIENT_CREDITS" {
		t.Fatal(out.Code, out.Body.String())
	}
	if out := h.call(identity.Admin, "POST", path, writer.token, []byte(`{"unknown":"`+strings.Repeat("x", 4096)+`"}`)); out.Code != 400 {
		t.Fatal("body limit", out.Code)
	}
	*h.now = h.now.Add(301 * time.Second)
	out = h.call(identity.Admin, "POST", path, writer.token, raw)
	if out.Code != 403 || errorCode(t, out) != "REAUTHENTICATION_REQUIRED" {
		t.Fatal("expired stepup", out.Code, out.Body.String())
	}
	h.stepUp(writer)
	if _, err := h.db.Exec(`UPDATE admin_users SET permissions='[]' WHERE id=$1`, writer.session.UserID); err != nil {
		t.Fatal(err)
	}
	out = h.call(identity.Admin, "POST", path, writer.token, raw)
	if out.Code != 403 || errorCode(t, out) != "FORBIDDEN" {
		t.Fatal("withdrawn adjust permission", out.Code, out.Body.String())
	}
}
