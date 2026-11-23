package httpapi

import (
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"testing"
)

func TestOperationParameterHTTPPermissionsHistoryAndErrors(t *testing.T) {
	h := newAdminHarness(t)
	reader := h.admin("parameter-reader@example.test", "operation.read")
	op := h.admin("parameter-operator@example.test", "operation.read", "operation.configure")
	finance := h.admin("parameter-finance@example.test", "operation.read", "finance.configure")
	base := "/api/v1/admin/operations/parameters"
	if got := h.call(identity.Admin, "GET", base, "", nil); got.Code != 401 {
		t.Fatal("anonymous", got.Code)
	}
	if got := h.call(identity.Admin, "GET", base, reader.token, nil); got.Code != 200 {
		t.Fatal("reader", got.Code, got.Body.String())
	}
	for _, key := range []string{"minimum_margin_ratio", "retry_multiplier", "credit_reference_price_cny"} {
		path := base + "/" + key + "/versions"
		body := []byte(`{"expectedVersion":"1","value":0.5,"reason":"finance change"}`)
		for _, token := range []string{op.token, reader.token} {
			if got := h.call(identity.Admin, "POST", path, token, body); got.Code != 403 {
				t.Fatal("non-finance draft", key, got.Code, got.Body.String())
			}
			if got := h.call(identity.Admin, "POST", path+"/2/publish", token, nil); got.Code != 403 {
				t.Fatal("non-finance publish", key, got.Code)
			}
			if got := h.call(identity.Admin, "POST", path+"/1/rollback", token, []byte(`{"expectedVersion":"1","reason":"rollback"}`)); got.Code != 403 {
				t.Fatal("non-finance rollback", key, got.Code)
			}
		}
		got := h.call(identity.Admin, "POST", path, finance.token, body)
		if got.Code != 201 {
			t.Fatal("finance draft", key, got.Code, got.Body.String())
		}
		var p struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(got.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if got = h.call(identity.Admin, "GET", path, reader.token, nil); got.Code != 200 {
			t.Fatal("history", got.Code, got.Body.String())
		}
		if got = h.call(identity.Admin, "POST", path+"/"+p.Version+"/publish", finance.token, nil); got.Code != 200 {
			t.Fatal("finance publish", key, got.Code, got.Body.String())
		}
		if got = h.call(identity.Admin, "POST", path+"/1/rollback", finance.token, []byte(`{"expectedVersion":"2","reason":"restore default"}`)); got.Code != 201 {
			t.Fatal("finance rollback", key, got.Code, got.Body.String())
		}
	}
	path := base + "/member_fee_limit_single/versions"
	if got := h.call(identity.Admin, "POST", path+"/999/publish", op.token, nil); got.Code != 404 {
		t.Fatal("missing version", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", path+"/nope/publish", op.token, nil); got.Code != 400 {
		t.Fatal("invalid version", got.Code)
	}
	if got := h.call(identity.Admin, "POST", path+"/999/rollback", op.token, []byte(`{"expectedVersion":"1","reason":"missing"}`)); got.Code != 404 {
		t.Fatal("missing rollback", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", path, op.token, []byte(`{"value":400,"reason":"missing expected version"}`)); got.Code != 400 {
		t.Fatal("missing version check", got.Code)
	}
}
