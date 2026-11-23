package httpapi

import (
	"context"
	billingstore "dianying.local/backend/internal/billing/store"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
)

func TestProjectQuoteReconfirmationHTTPKeepsIndependentRequestsAndAdoptionPreview(t *testing.T) {
	f := marketingConfirmationFixture(t)
	base := "/api/v1/workspaces/" + f.workspace.ID
	projectPath := base + "/projects/" + f.project
	read := func() assets.ProfileProject {
		t.Helper()
		r := f.h.call(identity.Merchant, "GET", projectPath, f.token, nil)
		var p assets.ProfileProject
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil {
			t.Fatal("project read", r.Code, r.Body.String())
		}
		return p
	}
	if p := read(); p.ConfirmationRequired || p.QuoteReview.Status != "checked" || len(p.QuoteReview.Scopes) != 0 {
		t.Fatal("no quote falsely stale", p)
	}
	f.quote(t, f.path, f.token, "request-a-original")
	r := f.h.call(identity.Merchant, "POST", projectPath+"/marketing-requests", f.token, []byte(`{"licenseRegion":"CN","draftId":"quote-input","revision":"1"}`), "Idempotency-Key", "second-request")
	var second creation.Admission
	if r.Code != 202 || json.Unmarshal(r.Body.Bytes(), &second) != nil {
		t.Fatal(r.Code, r.Body.String())
	}
	secondPath := projectPath + "/marketing-requests/" + second.VideoTaskID
	f.quote(t, secondPath, f.token, "request-b-original")
	if p := read(); p.ConfirmationRequired || len(p.QuoteReview.Scopes) != 0 {
		t.Fatal("ordinary pending fee falsely stale", p)
	}
	r = f.h.call(identity.Merchant, "POST", base+"/asset-profiles", f.token, []byte(`{"kind":"product","name":"报价范围商品"}`), "Idempotency-Key", "scope-profile")
	var profile assets.Profile
	if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &profile) != nil {
		t.Fatal(r.Code, r.Body.String())
	}
	previous := ""
	adopt := func(revision string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"expectedRevision": revision, "files": []any{}, "data": map[string]string{"name": "报价范围商品", "price": "10." + revision, "currency": "CNY"}})
		response := f.h.call(identity.Merchant, "POST", base+"/asset-profiles/"+profile.ID+"/versions", f.token, body, "Idempotency-Key", "scope-version-"+revision)
		var version assets.ProfileVersion
		if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &version) != nil {
			t.Fatal(response.Code, response.Body.String())
		}
		before := confirmationHTTPState(t, f.h.db)
		response = f.h.call(identity.Merchant, "GET", projectPath+"/profile-diff?profileId="+profile.ID+"&versionId="+version.ID, f.token, nil)
		var preview assets.ProfileAdoptionPreview
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &preview) != nil {
			t.Fatal(response.Code, response.Body.String())
		}
		want := 2
		if revision == "1" {
			want = 1
		}
		if len(preview.QuoteReview.Scopes) != want || preview.QuoteReview.Status != "checked" {
			t.Fatalf("proposed revision quote scopes: %+v", preview)
		}
		if confirmationHTTPState(t, f.h.db) != before {
			t.Fatal("preview changed quotes or financial facts")
		}
		body, _ = json.Marshal(map[string]any{"projectRef": f.project, "expectedProjectRevision": revision, "previousSnapshotId": previous, "confirmChanges": true, "profileId": profile.ID, "profileVersionId": version.ID})
		response = f.h.call(identity.Merchant, "POST", base+"/asset-snapshots", f.token, body, "Idempotency-Key", "scope-adopt-"+revision)
		var snapshot assets.ProfileSnapshot
		if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &snapshot) != nil {
			t.Fatal(response.Code, response.Body.String())
		}
		previous = snapshot.ID
	}
	adopt("0")
	if p := read(); !p.ConfirmationRequired || len(p.QuoteReview.Scopes) != 2 {
		t.Fatal("project latest quote concealed another request", p)
	}
	freshA := f.quote(t, f.path, f.token, "request-a-refreshed")
	if p := read(); len(p.QuoteReview.Scopes) != 1 || p.QuoteReview.Scopes[0].VideoTaskID != second.VideoTaskID {
		t.Fatal("requote cleared another request", p)
	}
	f.quote(t, secondPath, f.token, "request-b-refreshed")
	if p := read(); p.ConfirmationRequired || len(p.QuoteReview.Scopes) != 0 {
		t.Fatal("superseded quote permanently stale", p)
	}
	f.grant(t, 1000)
	if r = f.h.call(identity.Merchant, "POST", confirmPath(f.path, freshA), f.token, []byte(`{}`), "Idempotency-Key", "scope-consumed"); r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	adopt("1")
	if p := read(); len(p.QuoteReview.Scopes) != 1 || p.QuoteReview.Scopes[0].VideoTaskID != second.VideoTaskID {
		t.Fatal("consumed scope resurrected", p)
	}
	// Synthetic terminal task fact: the actual cancellation HTTP flow is outside 7.2.4.
	if _, err := f.h.db.Exec(`UPDATE creation_video_tasks SET status='canceled' WHERE id=$1`, second.VideoTaskID); err != nil {
		t.Fatal(err)
	}
	if p := read(); p.ConfirmationRequired || len(p.QuoteReview.Scopes) != 0 {
		t.Fatal("closed scope remained stale", p)
	}
	// An old unbound quote remains historical and explicitly unverifiable.
	if _, err := f.h.db.Exec(`INSERT INTO billing_units(id,workspace_id,business_key,scope,quote_snapshot,status,quote_status,expires_at) SELECT $1,workspace_id,'quote:legacy-unbound',scope,quote_snapshot-'confirmationId','open','open',expires_at FROM billing_units WHERE business_key=$2`, identity.NewID(), "quote:"+freshA.QuoteID); err != nil {
		t.Fatal(err)
	}
	if p := read(); p.QuoteReview.Status != "unverifiable" || p.ConfirmationRequired || len(p.QuoteReview.Scopes) != 0 {
		t.Fatal("legacy quote guessed current identity", p)
	}
	before := confirmationHTTPState(t, f.h.db)
	if r = f.h.call(identity.Merchant, "POST", confirmPath(f.path, freshA), f.token, []byte(`{}`), "Idempotency-Key", "scope-consumed"); r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	if confirmationHTTPState(t, f.h.db) != before {
		t.Fatal("hint changed successful receipt recovery")
	}
	for _, table := range []string{"creation_stages", "billing_units"} {
		t.Run("failure-"+table, func(t *testing.T) {
			if _, err := f.h.db.Exec(fmt.Sprintf(`ALTER TABLE %s RENAME TO reconfirmation_unavailable`, table)); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := f.h.db.Exec(fmt.Sprintf(`ALTER TABLE reconfirmation_unavailable RENAME TO %s`, table)); err != nil {
					t.Fatal(err)
				}
			}()
			response := f.h.call(identity.Merchant, "GET", projectPath, f.token, nil)
			if response.Code < 500 {
				t.Fatal("query failure reported no reconfirmation", response.Code, response.Body.String())
			}
		})
	}
	for _, path := range []string{base + "/projects/" + identity.NewID(), "/api/v1/workspaces/" + identity.NewID() + "/projects/" + f.project} {
		if response := f.h.call(identity.Merchant, "GET", path, f.token, nil); response.Code != 404 {
			t.Fatal("foreign scope disclosed", response.Code, response.Body.String())
		}
	}
	uid, peer := f.member(t, "member")
	if response := f.h.call(identity.Merchant, "GET", projectPath, peer, nil); response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	if _, err := f.h.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.workspace.ID, uid); err != nil {
		t.Fatal(err)
	}
	if response := f.h.call(identity.Merchant, "GET", projectPath, peer, nil); response.Code != 404 {
		t.Fatal("removed member read quote hints", response.Code, response.Body.String())
	}
}

func TestProjectQuoteReconfirmationUsesEstablishmentOrderAndSharedClock(t *testing.T) {
	f := marketingConfirmationFixture(t)
	ctx := context.Background()
	early, err := f.h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer early.Rollback()
	// Freeze the older transaction's start instant before the other quote is made.
	if _, err = early.ExecContext(ctx, `SELECT now()`); err != nil {
		t.Fatal(err)
	}
	existing := f.quote(t, f.path, f.token, "later-transaction-earlier-quote")
	if _, err = early.ExecContext(ctx, `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, f.project); err != nil {
		t.Fatal(err)
	}
	row, err := billingstore.New(early).ReadQuote(ctx, f.workspace.ID, existing.QuoteID, false)
	if err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Minute)
	row.ID = identity.NewID()
	row.Key = "quote:established-last"
	row.ExpiresAt = &expired
	if inserted, err := billingstore.New(early).InsertQuote(ctx, f.workspace.ID, row); err != nil || !inserted {
		t.Fatal(inserted, err)
	}
	if err = early.Commit(); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project
	response := f.h.call(identity.Merchant, "GET", path, f.token, nil)
	var p assets.ProfileProject
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &p) != nil {
		t.Fatal(response.Code, response.Body.String())
	}
	if len(p.QuoteReview.Scopes) != 1 || p.QuoteReview.Scopes[0].QuoteID != "established-last" || len(p.QuoteReview.Scopes[0].Reasons) != 1 || p.QuoteReview.Scopes[0].Reasons[0] != "expired" {
		t.Fatal("selected transaction start instead of quote establishment order", p.QuoteReview)
	}
	// A new current quote is valid now, then expires according to the injected
	// server clock used by confirmation, even if the asset adapter had another clock.
	fresh := f.quote(t, f.path, f.token, "clock-quote")
	deadline, err := time.Parse(time.RFC3339, fresh.ExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	f.options.Clock = func() time.Time { return deadline.Add(time.Second) }
	f.h.router = assembledMerchantRouter(t, f.options)
	response = f.h.call(identity.Merchant, "GET", path, f.token, nil)
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &p) != nil {
		t.Fatal(response.Code, response.Body.String())
	}
	if len(p.QuoteReview.Scopes) != 1 || p.QuoteReview.Scopes[0].QuoteID != fresh.QuoteID || p.QuoteReview.Scopes[0].Reasons[0] != "expired" {
		t.Fatal("quote hint ignored the shared server clock", p.QuoteReview)
	}
}
