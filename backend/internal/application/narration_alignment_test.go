package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func TestNarrationAlignmentPostgresPreviewAdoptionAndRecovery(t *testing.T) {
	f, _, _ := frozenRequestLicenseFixture(t)
	ctx := context.Background()
	profile := catalog.StaticProductProfile()
	profile.Name = "旁白候选测试"
	version := publishAdmissionProfile(t, f, profile.Name)
	pd, _ := catalog.ProductionProfileDigest(profile)
	refs := f.service.admissionReferences
	refs.DocumentDependencies = StoryboardDependencies(f.service.assets, f.creation)
	refs.DocumentAccess = StoryboardAlignmentAccess(f.creation, f.now)
	service := creationstore.NewService(f.transactions, f.now, refs)
	file, audio := identity.NewID(), identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic narration',clock_timestamp())`, file, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"audio","contentType":"audio/wav","durationSeconds":4,"streams":1}','dev-media-v1',clock_timestamp())`, audio, f.wid, file, strings.Repeat("d", 64)); err != nil {
		t.Fatal(err)
	}
	license, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: audio, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:narration-alignment"})
	if err != nil {
		t.Fatal(err)
	}
	c := storyboardContent()
	c.SchemaVersion = 2
	c.ProductionProfile = &creation.StoryboardProfileReference{SkillVersionID: version, ProfileKey: profile.Key, Digest: pd}
	cues := []creation.StoryboardCaptionCue{}
	c.CaptionCues = &cues
	gain := 1000
	c.AudioTracks = []creation.StoryboardAudio{{ID: "voice", FileVersionID: audio, FileSHA256: strings.Repeat("d", 64), Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "3000", OffsetMs: "500"}}
	base, err := service.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: c})
	if err != nil {
		t.Fatal(err)
	}
	in := creation.NarrationAlignmentInput{ExpectedRevision: "1", ExpectedProjectRevision: "0", TrackID: "voice", Transcript: "展示", Method: "imported_timestamps", Sentences: []creation.NarrationSentence{{StartMs: "700", EndMs: "1300", Text: "展"}, {StartMs: "2000", EndMs: "2900", Text: "示"}}}
	snapshot := func() string {
		out := map[string]json.RawMessage{}
		for _, table := range []string{"creation_storyboard_documents", "creation_storyboard_versions", "project_license_requirements", "identity_audit", "billing_units", "ai_attempts"} {
			var raw []byte
			if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]') FROM ` + table + ` x`).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			out[table] = raw
		}
		raw, _ := json.Marshal(out)
		return string(raw)
	}
	before := snapshot()
	candidate, err := service.PreviewNarrationAlignment(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot() != before {
		t.Fatal("candidate preview wrote business or audit facts")
	}
	if _, err = f.db.Exec(`CREATE FUNCTION fail_alignment_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.revision=2 THEN RAISE EXCEPTION 'SYNTHETIC_ALIGNMENT_SAVE'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_alignment_history BEFORE INSERT ON creation_storyboard_versions FOR EACH ROW EXECUTE FUNCTION fail_alignment_history()`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, candidate); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_ALIGNMENT_SAVE") {
		t.Fatal("save failure not propagated", err)
	}
	if snapshot() != before {
		t.Fatal("failed adoption partially changed history, head, licenses or audit")
	}
	if _, err = f.db.Exec(`DROP TRIGGER fail_alignment_history ON creation_storyboard_versions`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	docs := make([]creation.StoryboardDocument, 2)
	errs := make([]error, 2)
	for i := range docs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			docs[i], errs[i] = service.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, candidate)
		}(i)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || docs[0].Revision != "2" || docs[1].Digest != docs[0].Digest {
		t.Fatal("concurrent adoption did not recover one result", errs)
	}
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM creation_storyboard_versions`).Scan(&count); err != nil || count != 2 {
		t.Fatal("duplicate adoption revision", count, err)
	}
	other := in
	other.Method = "manual_correction"
	other.Sentences = append([]creation.NarrationSentence(nil), in.Sentences...)
	other.Sentences[0].EndMs = "1350"
	stale, err := creation.BuildNarrationAlignment(base, other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, stale); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("different old candidate overwrote current head", err)
	}
	changed := docs[0].Content
	changed.CaptionAlignments = append([]creation.StoryboardCaptionAlignment(nil), changed.CaptionAlignments...)
	changed.CaptionAlignments[0].CandidateDigest = strings.Repeat("e", 64)
	if _, err = service.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "2", ExpectedProjectRevision: "0", Content: changed}); err == nil {
		t.Fatal("self-reported provenance accepted without historical proof")
	}
	old, err := service.GetDocumentVersion(ctx, f.session, f.wid, f.project, "1")
	if err != nil || !reflect.DeepEqual(old.Content, base.Content) {
		t.Fatal("candidate adoption modified source revision", err)
	}
	// Simulate the separately tested profile-adoption revision advance without
	// changing any historical storyboard or the original adoption's identity.
	if _, err = f.db.Exec(`UPDATE projects SET revision=revision+1 WHERE workspace_id=$1 AND id=$2`, f.wid, f.project); err != nil {
		t.Fatal(err)
	}
	recovered, err := service.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, candidate)
	if err != nil || recovered.Revision != "2" || recovered.Digest != docs[0].Digest {
		t.Fatal("new project revision hid original committed adoption", err)
	}
	if err = f.service.assets.RevokeLicense(ctx, f.session, f.wid, license.ID); err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevision = "2"
	in.ExpectedProjectRevision = "1"
	var blocked *assets.LicenseBlockedError
	if _, err = service.PreviewNarrationAlignment(ctx, f.session, f.wid, f.project, in); !errors.As(err, &blocked) {
		t.Fatal("revoked audio used in preview")
	}
	if _, err = service.AdoptNarrationAlignment(ctx, f.session, f.wid, f.project, candidate); err == nil {
		t.Fatal("replay bypassed current audio license")
	}
	if _, err = service.PreviewNarrationAlignment(ctx, f.session, identity.NewID(), f.project, in); err == nil {
		t.Fatal("cross workspace preview allowed")
	}
	if _, err = f.db.Exec(`DELETE FROM merchant_sessions WHERE user_id=$1`, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.PreviewNarrationAlignment(ctx, f.session, f.wid, f.project, in); err == nil {
		t.Fatal("revoked session preview allowed")
	}
}
