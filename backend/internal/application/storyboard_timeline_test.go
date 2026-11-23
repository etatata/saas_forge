package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func TestStoryboardTimelineCannotUseLegacyNativeAdmission(t *testing.T) {
	line := billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}
	c := storyboardContent()
	c.SchemaVersion = 2
	if err := requireStoryboardNativeVideo(billing.MarketingBudget{Lines: []billing.QuoteLineSnapshot{line}}, c); !errors.Is(err, creation.ErrUnavailable) {
		t.Fatal("missing timeline compiler must fail as unavailable", err)
	}
}

func TestStoryboardTimelineExactSourcesAndAtomicHistory(t *testing.T) {
	f, _, _ := frozenRequestLicenseFixture(t)
	ctx := context.Background()
	version := publishAdmissionProfile(t, f, "字幕音轨测试规范")
	profile := catalog.StaticProductProfile()
	profile.Name = "字幕音轨测试规范"
	digest, err := catalog.ProductionProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	refs := f.service.admissionReferences
	refs.DocumentDependencies = StoryboardDependencies(f.service.assets, f.creation)
	service := creationstore.NewService(f.transactions, f.now, refs)
	old, err := service.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: storyboardContent()})
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "0"}); err != nil {
		t.Fatal(err)
	}
	file, audio := identity.NewID(), identity.NewID()
	sha := strings.Repeat("d", 64)
	if _, err = f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic audio metadata',clock_timestamp())`, file, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"audio","contentType":"audio/wav","durationSeconds":4,"streams":1}','dev-media-v1',clock_timestamp())`, audio, f.wid, file, sha); err != nil {
		t.Fatal(err)
	}
	license, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: audio, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:timeline-audio"})
	if err != nil {
		t.Fatal(err)
	}
	gain := 800
	c := storyboardContent()
	c.SchemaVersion = 2
	c.ProductionProfile = &creation.StoryboardProfileReference{SkillVersionID: version, ProfileKey: profile.Key, Digest: digest}
	c.AudioTracks = []creation.StoryboardAudio{{ID: "voice", FileVersionID: audio, FileSHA256: sha, Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "3000", OffsetMs: "500"}}
	cues := []creation.StoryboardCaptionCue{{ID: "cue-a", AudioTrackID: "voice", StartMs: "200", EndMs: "1400", Text: "合成"}, {ID: "cue-b", AudioTrackID: "voice", StartMs: "1600", EndMs: "2900", Text: "商品"}}
	c.CaptionCues = &cues
	write := creation.DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "0", Content: c}
	for _, tc := range []struct {
		name   string
		change func(*creation.StoryboardContent)
	}{
		{"wrong sha", func(c *creation.StoryboardContent) { c.AudioTracks[0].FileSHA256 = strings.Repeat("e", 64) }},
		{"source clip exceeds media", func(c *creation.StoryboardContent) { c.AudioTracks[0].OffsetMs = "1001" }},
		{"wrong exact file", func(c *creation.StoryboardContent) { c.AudioTracks[0].FileVersionID = identity.NewID() }},
		{"wrong profile digest", func(c *creation.StoryboardContent) { c.ProductionProfile.Digest = strings.Repeat("e", 64) }},
		{"wrong profile version", func(c *creation.StoryboardContent) { c.ProductionProfile.SkillVersionID = identity.NewID() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(c)
			var bad creation.StoryboardContent
			_ = json.Unmarshal(raw, &bad)
			tc.change(&bad)
			if _, err := service.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "0", Content: bad}); err == nil {
				t.Fatal("unverified exact source saved")
			}
		})
	}
	// This point is reachable only after all semantic source checks rejected.
	current, err := service.GetDocument(ctx, f.session, f.wid, f.project)
	if err != nil || current.Revision != "1" || !current.Confirmed || current.Digest != old.Digest {
		t.Fatal("rejected source changed the legacy confirmed head", current, err)
	}
	if _, err = f.db.Exec(`CREATE FUNCTION reject_timeline_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.revision=2 THEN RAISE EXCEPTION 'SYNTHETIC_TIMELINE_HISTORY'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_timeline_history BEFORE INSERT ON creation_storyboard_versions FOR EACH ROW EXECUTE FUNCTION reject_timeline_history()`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.SaveDocument(ctx, f.session, f.wid, f.project, write); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_TIMELINE_HISTORY") {
		t.Fatal("history fault not reached", err)
	}
	licenses, err := f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(licenses.Requirements) != 0 {
		t.Fatal("history failure partially saved new audio license source", licenses, err)
	}
	if _, err = f.db.Exec(`DROP TRIGGER reject_timeline_history ON creation_storyboard_versions`); err != nil {
		t.Fatal(err)
	}
	saved, err := service.SaveDocument(ctx, f.session, f.wid, f.project, write)
	if err != nil || saved.Revision != "2" || saved.Confirmed || !reflect.DeepEqual(saved.Content, c) {
		t.Fatal("timeline round trip failed", saved, err)
	}
	if _, err = service.SaveDocument(ctx, f.session, f.wid, f.project, write); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("concurrent revision accepted", err)
	}
	history, err := service.GetDocumentVersion(ctx, f.session, f.wid, f.project, "1")
	if err != nil || history.Digest != old.Digest || !history.Confirmed || history.Content.SchemaVersion != 1 || history.Content.CaptionCues != nil {
		t.Fatal("legacy confirmed history was changed", history, err)
	}
	licenses, err = f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(licenses.Requirements) != 1 || licenses.Requirements[0].SubjectID != audio || !reflect.DeepEqual(licenses.Requirements[0].Sources, []string{"storyboard"}) {
		t.Fatal("timeline did not replace automatic license sources", licenses, err)
	}
	if err = f.service.assets.RevokeLicense(ctx, f.session, f.wid, license.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: "2", ExpectedProjectRevision: "0"}); err == nil {
		t.Fatal("revoked timeline audio confirmed")
	}
	other := identity.NewID()
	if _, err = service.GetDocument(ctx, f.session, other, f.project); err == nil {
		t.Fatal("cross workspace timeline exposed")
	}
	if _, err = f.db.Exec(`DELETE FROM merchant_sessions WHERE user_id=$1`, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.GetDocument(ctx, f.session, f.wid, f.project); err == nil {
		t.Fatal("revoked session read timeline")
	}
}
