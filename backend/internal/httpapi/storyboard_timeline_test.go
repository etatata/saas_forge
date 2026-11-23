package httpapi

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func TestStoryboardTimelineHTTPVersionedRoundTrip(t *testing.T) {
	f := marketingConfirmationFixture(t)
	ctx := context.Background()
	var skill string
	if err := f.h.db.QueryRow(`SELECT id::text FROM platform_skills WHERE code='marketing_video'`).Scan(&skill); err != nil {
		t.Fatal(err)
	}
	detail, err := f.options.Catalog.Skill(ctx, f.admin.session, skill)
	if err != nil {
		t.Fatal(err)
	}
	draft := detail.Latest.SkillDraft
	profile := catalog.StaticProductProfile()
	draft.ProductionProfiles = []catalog.ProductionProfile{profile}
	detail, err = f.options.Catalog.SaveSkillDraft(ctx, f.admin.session, skill, detail.Skill.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	detail, err = f.options.Catalog.PublishSkill(ctx, f.admin.session, skill, detail.Skill.Revision, detail.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := catalog.ProductionProfileDigest(profile)
	refs := creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(f.options.Catalog), DocumentDependencies: application.StoryboardDependencies(f.options.Assets, f.create)}
	refs.DocumentAccess = application.StoryboardAlignmentAccess(f.create, func() time.Time { return *f.h.now })
	f.options.Creation = creationstore.NewService(f.h.transactions, nil, refs)
	f.h.router = assembledMerchantRouter(t, f.options)
	file, audio, sha := identity.NewID(), identity.NewID(), strings.Repeat("c", 64)
	if _, err = f.h.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic timeline audio',clock_timestamp())`, file, f.workspace.ID, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.h.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"audio","contentType":"audio/wav","durationSeconds":7,"streams":1}','dev-media-v1',clock_timestamp())`, audio, f.workspace.ID, file, sha); err != nil {
		t.Fatal(err)
	}
	at := *f.h.now
	if _, err = f.options.Assets.CreateLicense(ctx, f.session, f.workspace.ID, assets.LicenseInput{SubjectType: "file", SubjectID: audio, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: at.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: at.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:timeline-http"}); err != nil {
		t.Fatal(err)
	}
	gain := 900
	cues := []creation.StoryboardCaptionCue{{ID: "cue", AudioTrackID: "voice", StartMs: "200", EndMs: "2400", Text: "独立字幕"}}
	content := creation.StoryboardContent{SchemaVersion: 2, LicenseRegion: "CN", Script: "合成商品", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Characters: []creation.StoryboardCharacter{},
		Shots:       []creation.StoryboardShot{{ID: "opening", Title: "商品", StartMs: "0", EndMs: "6000", Dialogue: "独立字幕", CharacterIDs: []string{}}},
		AudioTracks: []creation.StoryboardAudio{{ID: "voice", FileVersionID: audio, FileSHA256: sha, Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "6000", OffsetMs: "500"}},
		CaptionCues: &cues, ProductionProfile: &creation.StoryboardProfileReference{SkillVersionID: detail.Latest.ID, ProfileKey: profile.Key, Digest: digest}}
	path := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/storyboard/document"
	write := creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content}
	raw, _ := json.Marshal(write)
	response := f.h.call(identity.Merchant, "PUT", path, f.token, raw)
	if response.Code != 200 {
		t.Fatal("valid timeline response", response.Code, response.Body.String())
	}
	var doc creation.StoryboardDocument
	if err = json.Unmarshal(response.Body.Bytes(), &doc); err != nil || !reflect.DeepEqual(doc.Content, content) {
		t.Fatal("response lost timeline or exact sources", err)
	}
	if got := f.h.call(identity.Merchant, "GET", path, f.token, nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"captionCues"`) {
		t.Fatal("timeline read response", got.Code)
	}
	write.ExpectedRevision = "1"
	raw, _ = json.Marshal(write)
	if got := f.h.call(identity.Merchant, "PUT", path, f.token, []byte(strings.Replace(string(raw), `"schemaVersion":2`, `"schemaVersion":1`, 1))); got.Code != 400 {
		t.Fatal("mixed legacy schema accepted", got.Code)
	}
	if got := f.h.call(identity.Merchant, "PUT", path, f.token, []byte(strings.Replace(string(raw), sha, strings.Repeat("d", 64), 1))); got.Code != 409 {
		t.Fatal("wrong audio bytes accepted", got.Code)
	}
	if got := f.h.call(identity.Merchant, "PUT", path, f.token, raw, "X-CSRF-Token", "forged"); got.Code != 403 {
		t.Fatal("timeline write bypassed CSRF", got.Code)
	}
	write.ExpectedRevision = "0"
	raw, _ = json.Marshal(write)
	if got := f.h.call(identity.Merchant, "PUT", path, f.token, raw); got.Code != 409 {
		t.Fatal("stale timeline write accepted", got.Code)
	}
	check, err := f.options.Assets.RunProjectLicenseCheck(ctx, f.session, f.workspace.ID, f.project, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.options.Assets.ConfirmProjectLicenseCheck(ctx, f.session, f.workspace.ID, f.project, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	if got := f.h.call(identity.Merchant, "POST", path+"/confirm", f.token, []byte(`{"expectedRevision":"1","expectedProjectRevision":"0"}`)); got.Code != 409 {
		t.Fatal("unreviewed narration confirmed", got.Code)
	}
	in := creation.NarrationAlignmentInput{ExpectedRevision: "1", ExpectedProjectRevision: "0", TrackID: "voice", Transcript: "独立字幕", Method: "imported_timestamps", Sentences: []creation.NarrationSentence{{StartMs: "700", EndMs: "2900", Text: "独立字幕"}}}
	raw, _ = json.Marshal(in)
	preview := f.h.call(identity.Merchant, "POST", path+"/narration-alignment-candidates", f.token, raw)
	if preview.Code != 200 {
		t.Fatal("alignment preview", preview.Code, preview.Body.String())
	}
	var candidate creation.NarrationAlignmentCandidate
	if err = json.Unmarshal(preview.Body.Bytes(), &candidate); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(candidate)
	for i := 0; i < 2; i++ {
		got := f.h.call(identity.Merchant, "PUT", path+"/narration-alignment", f.token, raw)
		if got.Code != 200 {
			t.Fatal("alignment adoption/replay", got.Code, got.Body.String())
		}
		var adopted creation.StoryboardDocument
		if err = json.Unmarshal(got.Body.Bytes(), &adopted); err != nil || adopted.Revision != "2" || adopted.Confirmed || len(adopted.Content.CaptionAlignments) != 1 {
			t.Fatal("adoption replaced original or confirmed implicitly", err)
		}
	}
	if got := f.h.call(identity.Merchant, "POST", path+"/confirm", f.token, []byte(`{"expectedRevision":"2","expectedProjectRevision":"0"}`)); got.Code != 200 {
		t.Fatal("timeline confirmation", got.Code, got.Body.String())
	}
	if got := f.h.call(identity.Merchant, "GET", path+"/versions/2", f.token, nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"confirmed":true`) {
		t.Fatal("confirmed timeline history unavailable", got.Code)
	}
}
