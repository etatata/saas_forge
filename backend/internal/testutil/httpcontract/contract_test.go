package httpcontract

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func sourceContract(t *testing.T) *Contract {
	t.Helper()
	root, e := filepath.Abs("../../../../contracts/openapi/root.yaml")
	if e != nil {
		t.Fatal(e)
	}
	c, e := Open(root)
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestResponseContractRejectsUndeclaredStatusMediaAndInvalidBody(t *testing.T) {
	c := sourceContract(t)
	op, e := c.Operation("GET", "/api/v1/health/live")
	if e != nil {
		t.Fatal(e)
	}
	h := http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}
	if e = c.Check(op, 200, h, []byte(`{"status":"alive"}`)); e != nil {
		t.Fatal(e)
	}
	for _, tt := range []struct {
		name        string
		status      int
		media, body string
	}{
		{"undeclared_status", 418, "application/json", `{"status":"alive"}`},
		{"wrong_media", 200, "text/plain", `{"status":"alive"}`},
		{"missing_media", 200, "", `{"status":"alive"}`},
		{"wrong_enum", 200, "application/json", `{"status":"ready"}`},
		{"missing_required", 200, "application/json", `{}`},
		{"unknown_property", 200, "application/json", `{"status":"alive","extra":true}`},
		{"invalid_json", 200, "application/json", `{"status":`},
		{"trailing_document", 200, "application/json", `{"status":"alive"} {}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if e := c.Check(op, tt.status, http.Header{"Content-Type": []string{tt.media}}, []byte(tt.body)); e == nil {
				t.Fatal("accepted response drift")
			}
		})
	}
}

func TestResponseContractEnforcesExactNumbersNullOmissionAndUTC(t *testing.T) {
	c := sourceContract(t)
	for _, tt := range []struct {
		name, schema string
		value        any
		valid        bool
	}{
		{"large_credits", "Credits", "9007199254740993", true},
		{"numeric_credits", "Credits", json.Number("9007199254740993"), false},
		{"fractional_credits", "Credits", "1.1", false},
		{"decimal_string", "Decimal", "0.000000000000000001", true},
		{"numeric_decimal", "Decimal", json.Number("0.000000000000000001"), false},
		{"decimal_exponent", "Decimal", "1e-18", false},
		{"positive_quote_quantity", "BillingQuoteQuantity", "0.000000000000000001", true},
		{"zero_quote_quantity", "BillingQuoteQuantity", "0.000", false},
		{"null_cursor", "PageInfo", map[string]any{"nextCursor": nil}, true},
		{"omitted_cursor", "PageInfo", map[string]any{}, false},
		{"empty_cursor", "PageInfo", map[string]any{"nextCursor": ""}, false},
		{"utc", "Timestamp", "2026-11-17T00:00:00Z", true},
		{"offset", "Timestamp", "2026-11-17T08:00:00+08:00", false},
		{"invalid_calendar", "Timestamp", "2026-02-30T00:00:00Z", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := c.CheckSchema(tt.schema, tt.value)
			if (e == nil) != tt.valid {
				t.Fatalf("schema validity=%t want %t", e == nil, tt.valid)
			}
		})
	}
}

func TestResponseContractResolvesSourceReferencesAndKeepsDiagnosticsPrivate(t *testing.T) {
	c := sourceContract(t)
	if _, e := c.Operation("GET", "/api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/quote-summary"); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Operation("GET", "/api/v1/not-contracted"); e == nil {
		t.Fatal("accepted missing operation")
	}
	op, _ := c.Operation("GET", "/api/v1/health/live")
	const secret = "SYNTHETIC_PRIVATE_RESPONSE_VALUE"
	e := c.Check(op, 200, http.Header{"Content-Type": []string{"application/json"}}, []byte(`{"status":"`+secret+`"}`))
	if e == nil || strings.Contains(e.Error(), secret) {
		t.Fatal("unsafe or missing schema failure")
	}
}

func TestResponseContractRejectsBodiesOnNoContent(t *testing.T) {
	c := sourceContract(t)
	op, e := c.Operation("POST", "/api/v1/auth/logout")
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Check(op, 204, http.Header{}, nil); e != nil {
		t.Fatal(e)
	}
	if e = c.Check(op, 204, http.Header{"Content-Type": []string{"application/json"}}, []byte(`{}`)); e == nil {
		t.Fatal("204 accepted a body")
	}
}

func TestResponseContractKeepsInputAndOutputExtensionsSeparatelyClosed(t *testing.T) {
	c := sourceContract(t)
	input := map[string]any{"objectKind": "capability", "objectId": "00000000-0000-4000-8000-000000000001", "capabilityCode": "video.image_to_video", "provider": "bailian", "accountRef": "bailian-m1-cn-beijing", "region": "cn-beijing", "model": "synthetic-video", "requestId": "synthetic-request", "externalId": "synthetic-external", "inputSpec": map[string]any{}, "outputSpec": map[string]any{}, "recoverySpec": map[string]any{}, "usage": map[string]any{}, "cost": map[string]any{}, "state": "verified", "evidenceRef": "synthetic:contract"}
	if e := c.CheckSchema("CatalogVerificationInput", input); e != nil {
		t.Fatal(e)
	}
	output := map[string]any{}
	for k, v := range input {
		output[k] = v
	}
	output["id"] = "00000000-0000-4000-8000-000000000002"
	output["verifiedBy"] = "00000000-0000-4000-8000-000000000003"
	output["verifiedAt"] = "2026-11-17T00:00:00Z"
	if e := c.CheckSchema("CatalogVerification", output); e != nil {
		t.Fatal(e)
	}
	if e := c.CheckSchema("CatalogVerificationInput", output); e == nil {
		t.Fatal("input accepted server-only fields")
	}
	output["credential"] = "SYNTHETIC_PRIVATE_VALUE"
	if e := c.CheckSchema("CatalogVerification", output); e == nil || strings.Contains(e.Error(), "SYNTHETIC_PRIVATE_VALUE") {
		t.Fatal("output accepted extra field or leaked its value")
	}
}

func TestResponseContractRejectsMismatchedErrorIdentityAndRoutingMedia(t *testing.T) {
	c := sourceContract(t)
	body := []byte(`{"code":"NOT_FOUND","messageKey":"http.notFound","params":{},"details":[],"requestId":"synthetic-header"}`)
	headers := http.Header{"Content-Type": []string{"application/json"}, "X-Request-Id": []string{"synthetic-header"}}
	op, e := c.Operation("GET", "/api/v1/health/live")
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Check(op, 500, headers, body); e != nil {
		t.Fatal(e)
	}
	for _, status := range []int{404, 405} {
		if e = c.CheckRoutingError(status, headers, body); e != nil {
			t.Fatal(e)
		}
	}
	wrong := headers.Clone()
	wrong.Set("X-Request-ID", "synthetic-other")
	if e = c.Check(op, 500, wrong, body); e == nil {
		t.Error("registered error accepted a different header request identity")
	}
	if e = c.CheckRoutingError(404, wrong, body); e == nil {
		t.Error("routing error accepted a different header request identity")
	}
	wrong = headers.Clone()
	wrong.Set("Content-Type", "text/plain")
	if e = c.CheckRoutingError(404, wrong, body); e == nil {
		t.Error("routing error accepted a wrong media type")
	}
}
