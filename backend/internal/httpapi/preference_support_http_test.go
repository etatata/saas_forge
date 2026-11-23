package httpapi

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func preferenceHTTPFixture(t *testing.T) marketingConfirmationHTTPFixture {
	t.Helper()
	f := marketingConfirmationFixture(t)
	create, err := f.create.WithInputConfig([]byte(strings.Repeat("P", 32)), creationstore.InputPorts(f.h.transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(f.options.Catalog), Skills: catalogstore.DraftSkillsQuery(f.options.Catalog)}))
	if err != nil {
		t.Fatal(err)
	}
	f.create, f.options.Creation = create, create
	f.h.router = assembledMerchantRouter(t, f.options)
	return f
}

func preferenceHTTPCounts(t *testing.T, f marketingConfirmationHTTPFixture) []int {
	t.Helper()
	out := make([]int, 5)
	if err := f.h.db.QueryRow(`SELECT (SELECT count(*) FROM billing_units),(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM creation_requests)`).Scan(&out[0], &out[1], &out[2], &out[3], &out[4]); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPreferenceSupportHTTPExactVersionReadOnlyAndWorkspaceIsolation(t *testing.T) {
	f := preferenceHTTPFixture(t)
	base := "/api/v1/workspaces/" + f.workspace.ID + "/creative-input-skills"
	before := preferenceHTTPCounts(t, f)
	response := f.h.call(identity.Merchant, "GET", base, f.token, nil)
	var page struct {
		Items []catalog.DraftSkill `json:"items"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].PreferenceSupport == nil || page.Items[0].PreferenceSupport.Status != "supported" {
		t.Fatal("actual support missing", response.Code, response.Body.String())
	}
	version := *page.Items[0].VersionID
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("private scope was cacheable")
	}
	response = f.h.call(identity.Merchant, "GET", base+"?skillVersionId="+version, f.token, nil)
	if response.Code != 200 {
		t.Fatal("exact published source unavailable", response.Code)
	}
	response = f.h.call(identity.Merchant, "GET", base+"?skillVersionId=11111111-1111-4111-8111-111111111111", f.token, nil)
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 0 {
		t.Fatal("unknown exact version replaced by current head", response.Code, response.Body.String())
	}
	if got := f.h.call(identity.Merchant, "GET", base+"?skillVersionId=malformed", f.token, nil); got.Code != 400 {
		t.Fatal("invalid version accepted", got.Code)
	}
	if got := f.h.call(identity.Merchant, "GET", base+"?skillVersionId=", f.token, nil); got.Code != 400 {
		t.Fatal("empty exact version silently selected head", got.Code)
	}
	foreign := "/api/v1/workspaces/" + identity.NewID() + "/creative-input-skills"
	if got := f.h.call(identity.Merchant, "GET", foreign, f.token, nil); got.Code != 403 && got.Code != 404 {
		t.Fatal("foreign workspace disclosed support", got.Code)
	}
	if after := preferenceHTTPCounts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("read-only support created business facts", before, after)
	}
}

func TestPreferenceSupportHTTPNewQuoteRejectsUnreviewedUnsupportedAndStaleCandidates(t *testing.T) {
	f := preferenceHTTPFixture(t)
	response := f.h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+f.workspace.ID+"/creative-input-skills", f.token, nil)
	var page struct {
		Items []catalog.DraftSkill `json:"items"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].PreferenceSupport == nil {
		t.Fatal("fixture support unavailable", response.Code)
	}
	skill := page.Items[0]
	base := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/marketing-requests"
	for _, name := range []string{"unreviewed", "unsupported", "stale", "valid"} {
		t.Run(name, func(t *testing.T) {
			preferences := map[string]json.RawMessage{"aspectRatio": json.RawMessage(`"9:16"`), "duration": json.RawMessage(`"6s"`), "resolution": json.RawMessage(`"720p"`)}
			digest := skill.PreferenceSupport.Digest
			if name == "stale" {
				digest = strings.Repeat("f", 64)
			}
			if name != "unreviewed" {
				preferences["_review"] = json.RawMessage(`{"supportDigest":"` + digest + `","conflicts":{}}`)
			}
			if name == "unsupported" {
				preferences["resolution"] = json.RawMessage(`"1080p"`)
			}
			draft, err := f.create.SaveInput(context.Background(), f.session, f.workspace.ID, "preference-"+name, creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成商品", SkillVersionID: skill.VersionID, Preferences: preferences, Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}}})
			if err != nil {
				t.Fatal("candidate could not be saved", err)
			}
			body, _ := json.Marshal(map[string]string{"draftId": draft.ID, "revision": draft.Revision, "licenseRegion": "CN"})
			sent := f.h.call(identity.Merchant, "POST", base, f.token, body, "Idempotency-Key", "preference-send-"+name)
			var admitted creation.Admission
			if sent.Code != 202 || json.Unmarshal(sent.Body.Bytes(), &admitted) != nil {
				t.Fatal("candidate sending failed", sent.Code, sent.Body.String())
			}
			path := base + "/" + admitted.VideoTaskID
			before := preferenceHTTPCounts(t, f)
			summary := f.h.call(identity.Merchant, "GET", path+"/quote-summary", f.token, nil)
			if name != "valid" {
				want := 400
				if name == "stale" {
					want = 409
				}
				if summary.Code != want {
					t.Fatal("unreviewed candidate quoted", name, summary.Code, summary.Body.String())
				}
				got := f.h.call(identity.Merchant, "POST", path+"/total-quotes", f.token, []byte(`{"summaryDigest":"`+strings.Repeat("a", 64)+`"}`), "Idempotency-Key", "preference-total-"+name)
				if got.Code != want {
					t.Fatal("direct quote bypass", name, got.Code, got.Body.String())
				}
				if after := preferenceHTTPCounts(t, f); !reflect.DeepEqual(before, after) {
					t.Fatal("rejected quote changed business facts", before, after)
				}
				return
			}
			var reviewed struct {
				Digest string `json:"digest"`
			}
			if summary.Code != 200 || json.Unmarshal(summary.Body.Bytes(), &reviewed) != nil || reviewed.Digest == "" {
				t.Fatal("valid review refused", summary.Code, summary.Body.String())
			}
			body, _ = json.Marshal(map[string]string{"summaryDigest": reviewed.Digest})
			quoted := f.h.call(identity.Merchant, "POST", path+"/total-quotes", f.token, body, "Idempotency-Key", "preference-total-valid")
			if quoted.Code != 200 {
				t.Fatal("valid quote refused", quoted.Code, quoted.Body.String())
			}
			if _, err = f.h.db.Exec(`UPDATE platform_capability_tiers SET status='disabled'`); err != nil {
				t.Fatal(err)
			}
			replay := f.h.call(identity.Merchant, "POST", path+"/total-quotes", f.token, body, "Idempotency-Key", "preference-total-valid")
			if replay.Code != 200 || replay.Body.String() != quoted.Body.String() {
				t.Fatal("original quote replay reread current support", replay.Code, replay.Body.String())
			}
		})
	}
}
