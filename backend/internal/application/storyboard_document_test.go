package application

import (
	"context"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"errors"
	"testing"
)

func storyboardContent() creation.StoryboardContent {
	return creation.StoryboardContent{LicenseRegion: "CN", SchemaVersion: 1, Script: "合成商品", DurationMs: "3000", AspectRatio: "9:16", Resolution: "720p", Characters: []creation.StoryboardCharacter{}, AudioTracks: []creation.StoryboardAudio{}, Shots: []creation.StoryboardShot{{ID: "shot-a", Title: "商品", StartMs: "0", EndMs: "3000", Dialogue: "展示", CharacterIDs: []string{}}}}
}
func TestSharedStoryboardDocumentPostgres(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	in := creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: storyboardContent()}
	d, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Revision != "1" {
		t.Fatal(d)
	}
	confirmed, err := f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "0"})
	if err != nil || !confirmed.Confirmed {
		t.Fatal(confirmed, err)
	}
	// A write failure after changing the head must also roll the head back.
	if _, err = f.db.Exec(`CREATE FUNCTION reject_document_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_DOCUMENT_HISTORY_FAILURE'; END $$; CREATE TRIGGER reject_document_history BEFORE INSERT ON creation_storyboard_versions FOR EACH ROW EXECUTE FUNCTION reject_document_history()`); err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevision = "1"
	in.Content.Script = "新修订"
	if _, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, in); err == nil {
		t.Fatal("history failure ignored")
	}
	if _, err = f.db.Exec(`DROP TRIGGER reject_document_history ON creation_storyboard_versions`); err != nil {
		t.Fatal(err)
	}
	current, err := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if err != nil || current.Revision != "1" || !current.Confirmed || current.Content.Script != "合成商品" {
		t.Fatal("partial commit", current, err)
	}
	d, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, in)
	if err != nil || d.Revision != "2" || d.Confirmed {
		t.Fatal(d, err)
	}
	old, err := f.creation.GetDocumentVersion(ctx, f.session, f.wid, f.project, "1")
	if err != nil || !old.Confirmed || old.Content.Script != "合成商品" {
		t.Fatal("history overwritten", old, err)
	}
	if _, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "0"}); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale confirm", err)
	}
	// A member with another identity must see the project head, not a private copy.
	uid := identity.NewID()
	if _, err = f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'storyboard-peer@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	peer, _, err := f.auth.Login(ctx, identity.Merchant, "storyboard-peer@example.test", "input-admission-fixture-only", "", "storyboard-peer")
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.creation.GetDocument(ctx, peer, f.wid, f.project)
	if err != nil || got.ID != d.ID {
		t.Fatal(got, err)
	}
	in.ExpectedRevision = "2"
	in.Content.Shots[0].KeyframeVersionID = new(string)
	*in.Content.Shots[0].KeyframeVersionID = identity.NewID()
	if _, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, in); err == nil {
		t.Fatal("unknown file accepted")
	}
}
