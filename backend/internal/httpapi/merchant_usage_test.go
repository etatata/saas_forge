package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestMerchantUsageReadsWalletAndScopedLedger(t *testing.T) {
	h := newAdminHarness(t)
	ctx := context.Background()
	token, space := h.merchant()
	session, err := h.svc.Authenticate(ctx, identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	bill := billingstore.NewService(h.transactions, func() time.Time { return *h.now })
	if err = bill.Grant(ctx, session, space.ID, "usage-fixture-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err = bill.Reserve(ctx, session, space.ID, "usage-fixture-reserve", 15); err != nil {
		t.Fatal(err)
	}
	if err = bill.Settle(ctx, session, space.ID, "usage-fixture-reserve", 10); err != nil {
		t.Fatal(err)
	}
	if err = bill.Release(ctx, session, space.ID, "usage-fixture-reserve", 5); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/workspaces/" + space.ID + "/billing/usage"
	result := h.call(identity.Merchant, http.MethodGet, path+"?limit=1", token, nil)
	var report struct {
		WorkspaceID string `json:"workspaceId"`
		Wallet      struct{ Available, Reserved string }
		Summary     struct{ Settled, Returned, Net string }
		Items       []struct {
			ID, Kind, Amount, OriginalEntryID, OriginalAmount string
			OriginalPostedAt                                  time.Time
		}
		NextCursor string
	}
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &report) != nil {
		t.Fatalf("usage status=%d body=%s", result.Code, result.Body)
	}
	if report.WorkspaceID != space.ID || report.Wallet.Available != "90" || report.Wallet.Reserved != "0" || report.Summary.Settled != "10" || report.Summary.Returned != "0" || report.Summary.Net != "10" || len(report.Items) != 1 || report.NextCursor == "" {
		t.Fatalf("usage body=%s", result.Body)
	}
	first := report.Items[0].ID
	result = h.call(identity.Merchant, http.MethodGet, path+"?limit=1&cursor="+report.NextCursor, token, nil)
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &report) != nil || len(report.Items) != 1 || report.Items[0].ID == first || report.Summary.Net != "10" {
		t.Fatalf("next page status=%d body=%s", result.Code, result.Body)
	}
	chargeAt := *h.now
	*h.now = chargeAt.Add(24 * time.Hour)
	token, _ = h.merchant()
	session, err = h.svc.Authenticate(ctx, identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	if err = bill.Refund(ctx, session, space.ID, "usage-fixture-reserve", 3); err != nil {
		t.Fatal(err)
	}
	result = h.call(identity.Merchant, http.MethodGet, path+"?fromDate="+chargeAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly)+"&beforeDate="+chargeAt.UTC().AddDate(0, 0, 3).Format(time.DateOnly), token, nil)
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &report) != nil || report.Summary.Net != "7" || report.Summary.Returned != "3" || report.Wallet.Available != "93" {
		t.Fatalf("return status=%d body=%s", result.Code, result.Body)
	}
	var settledID, originalID string
	for _, item := range report.Items {
		switch item.Kind {
		case "generation_settle":
			settledID = item.ID
		case "generation_refund":
			originalID = item.OriginalEntryID
		}
	}
	if originalID == "" || originalID != settledID {
		t.Fatalf("refund original posting mismatch: %s", result.Body)
	}
	zone := time.FixedZone("CST", 8*60*60)
	fromDate := h.now.In(zone).Format(time.DateOnly)
	beforeDate := h.now.In(zone).AddDate(0, 0, 1).Format(time.DateOnly)
	result = h.call(identity.Merchant, http.MethodGet, path+"?fromDate="+fromDate+"&beforeDate="+beforeDate, token, nil)
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &report) != nil || report.Summary.Settled != "0" || report.Summary.Net != "-3" || len(report.Items) != 1 {
		t.Fatalf("return-only period status=%d body=%s", result.Code, result.Body)
	}
	entry := report.Items[0]
	if entry.OriginalEntryID != settledID || entry.OriginalAmount != "10" || !entry.OriginalPostedAt.Equal(chargeAt) {
		t.Fatalf("original charge missing after filtering: %s", result.Body)
	}
	result = h.call(identity.Merchant, http.MethodGet, path+"?fromDate=2026-02-30&beforeDate=2026-03-02", token, nil)
	if result.Code != http.StatusBadRequest {
		t.Fatalf("invalid date accepted: %d", result.Code)
	}
	result = h.call(identity.Merchant, http.MethodGet, path+"?cursor=bad", token, nil)
	if result.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor accepted: %d", result.Code)
	}
	other := h.call(identity.Merchant, http.MethodGet, "/api/v1/workspaces/"+kernel.NewID()+"/billing/usage", token, nil)
	if other.Code != http.StatusForbidden && other.Code != http.StatusNotFound {
		t.Fatalf("other workspace accepted: %d", other.Code)
	}
}
