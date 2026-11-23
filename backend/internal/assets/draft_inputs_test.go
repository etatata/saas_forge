package assets

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"dianying.local/backend/internal/assets/readmodel/mentions"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func privateDraftService(t *testing.T, f uploadFixture) *creation.Service {
	t.Helper()
	s, err := f.creation.WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(f.transactions, creationstore.ReferenceQueries{}))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDraftSummaryUsesDefaultMarketingAndRejectsUnreadyOrForeignCandidates(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, "draft-skill@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.PublishSkill(ctx, f.db, actor, "marketing_video", "营销视频"); err != nil {
		t.Fatal(err)
	}
	s, err := f.creation.WithInputConfig([]byte(strings.Repeat("D", 32)), creationstore.InputPorts(f.transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(f.catalog), Mention: func(ctx context.Context, tx *sql.Tx, wid, kind, id, version string) (string, bool, error) {
		return ResolveDraftMention(ctx, mentions.New(tx), wid, kind, id, version)
	}}))
	if err != nil {
		t.Fatal(err)
	}
	u, raw := f.create(t)
	if _, err := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	input := creativeInput("为合成咖啡店制作活动视频")
	input.Attachments = []creation.InputAttachment{{ID: identity.NewID(), Name: "候选图片", UploadID: &u.ID, FileVersionID: &u.VersionID}}
	other, err := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "其他空间", "draft-other-space")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := f.s.CreateProfile(ctx, f.session, other.WorkspaceID, "product", "不得泄露的其他空间资料")
	if err != nil {
		t.Fatal(err)
	}
	foreignVersion, err := f.s.CreateProfileVersion(ctx, f.session, other.WorkspaceID, foreign.ID, []byte(`{"name":"不得泄露的其他空间资料"}`))
	if err != nil {
		t.Fatal(err)
	}
	input.Mentions = []creation.InputMention{{Kind: "product", ID: foreign.ID, VersionID: foreignVersion.ID}}
	draft, err := s.SaveInput(ctx, f.session, f.wid, "summary", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: input})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := s.SummarizeInput(ctx, f.session, f.wid, draft.ID, draft.Revision)
	if err != nil || !summary.Skill.Defaulted || summary.Skill.Code != "marketing_video" || !summary.Skill.Available || summary.InputReady || summary.GenerationAllowed {
		t.Fatal("summary implied readiness or lost default skill", summary, err)
	}
	if len(summary.Attachments) != 1 || summary.Attachments[0].Ready || len(summary.Mentions) != 1 || summary.Mentions[0].Available || summary.Mentions[0].Name != "" {
		t.Fatal("unready/unknown reference resolved", summary)
	}
	if _, err := f.s.Complete(ctx, f.session, f.wid, u.ID); err != nil {
		t.Fatal(err)
	}
	input.Mentions = []creation.InputMention{}
	draft, err = s.SaveInput(ctx, f.session, f.wid, draft.ID, creation.InputWrite{ExpectedRevision: draft.Revision, Mode: "advanced", Content: input})
	if err != nil {
		t.Fatal(err)
	}
	summary, err = s.SummarizeInput(ctx, f.session, f.wid, draft.ID, draft.Revision)
	if err != nil || !summary.InputReady || summary.GenerationAllowed || !summary.Attachments[0].Ready {
		t.Fatal("ready input summary did not recheck facts", summary, err)
	}
	if _, err := s.SummarizeInput(ctx, f.session, f.wid, draft.ID, "1"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale summary accepted", err)
	}
	var tasks int
	if err := f.db.QueryRow(`SELECT count(*) FROM projects`).Scan(&tasks); err != nil || tasks != 0 {
		t.Fatal("summary created a project", tasks, err)
	}
}

func TestCreativeDraftListsAndBodiesArePrivateToRealMembers(t *testing.T) {
	f := fixture(t)
	s := privateDraftService(t, f)
	ctx := context.Background()
	for _, id := range []string{"private-a", "private-b", "private-c"} {
		if _, err := s.SaveInput(ctx, f.session, f.wid, id, creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput(id)}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.ListInputs(ctx, f.session, f.wid, "", 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatal("pagination failed", page, err)
	}
	next, err := s.ListInputs(ctx, f.session, f.wid, *page.NextCursor, 2)
	if err != nil || len(next.Items) != 1 || next.NextCursor != nil || next.Items[0].ID == page.Items[0].ID {
		t.Fatal("cursor lost scope or repeated items", next, err)
	}
	uid := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'draft-member@example.test',password_hash,email_verified_at FROM merchant_users WHERE id=$2`, uid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	member, _, err := f.auth.Login(ctx, identity.Merchant, "draft-member@example.test", "local-upload-fixture-only", "", "draft-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetInput(ctx, member, f.wid, page.Items[0].ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("member read someone else's draft", err)
	}
	if got, err := s.ListInputs(ctx, member, f.wid, "", 2); err != nil || len(got.Items) != 0 {
		t.Fatal("member saw other draft metadata", got, err)
	}
	if _, err := s.ListInputs(ctx, member, f.wid, *page.NextCursor, 2); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("cross-account cursor accepted", err)
	}
	if _, err := f.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListInputs(ctx, member, f.wid, "", 2); err == nil {
		t.Fatal("removed member retained access")
	}
	if err := f.auth.Logout(ctx, identity.Merchant, f.raw); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetInput(ctx, f.session, f.wid, page.Items[0].ID); err == nil {
		t.Fatal("revoked session read body")
	}
}
func creativeInput(prompt string) creation.InputContent {
	return creation.InputContent{Prompt: prompt, Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{"aspectRatio": json.RawMessage(`"auto"`)}}
}

func TestPrivateCreativeDraftRestoresAcrossModesWithoutPlaintextMetadata(t *testing.T) {
	f := fixture(t)
	s := privateDraftService(t, f)
	ctx := context.Background()
	in := creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput("合成草稿：周末咖啡活动")}
	draft, err := s.SaveInput(ctx, f.session, f.wid, "private-one", in)
	if err != nil || draft.Revision != "1" || draft.SchemaVersion != 1 {
		t.Fatal(draft, err)
	}
	in.ExpectedRevision = draft.Revision
	in.Mode = "advanced"
	skill := identity.NewID()
	in.Content.SkillVersionID = &skill
	draft, err = s.SaveInput(ctx, f.session, f.wid, draft.ID, in)
	if err != nil || draft.Mode != "advanced" || draft.Content.Prompt != in.Content.Prompt || string(draft.Content.Preferences["aspectRatio"]) != `"auto"` {
		t.Fatal("mode switch lost input", draft, err)
	}
	restored, err := s.GetInput(ctx, f.session, f.wid, draft.ID)
	if err != nil || restored.Revision != "2" || restored.Content.SkillVersionID == nil || *restored.Content.SkillVersionID != skill {
		t.Fatal("restore failed", restored, err)
	}
	var metadata string
	var ciphertext []byte
	if err := f.db.QueryRow(`SELECT d.content::text,b.body_ciphertext FROM creative_drafts d JOIN creative_draft_bodies b USING(workspace_id,user_id,id) WHERE d.id=$1`, draft.ID).Scan(&metadata, &ciphertext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(metadata, in.Content.Prompt) || strings.Contains(metadata, skill) || bytes.Contains(ciphertext, []byte(in.Content.Prompt)) {
		t.Fatal("private input leaked into ordinary metadata/plaintext")
	}
	if _, err = s.SaveInput(ctx, f.session, f.wid, draft.ID, in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	if got, err := s.GetInput(ctx, f.session, f.wid, draft.ID); err != nil || got.Revision != "2" {
		t.Fatal("conflict changed saved input", got, err)
	}
}

func TestCreativeDraftIdentityIsolationLegacyPreservationAndAAD(t *testing.T) {
	f := fixture(t)
	s := privateDraftService(t, f)
	ctx := context.Background()
	if _, err := f.db.Exec(`INSERT INTO creative_drafts(workspace_id,user_id,id,mode,content,revision) VALUES($1,$2,'legacy','guided','{"prompt":"legacy-preserved","unknown":true}',1)`, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.GetInput(ctx, f.session, f.wid, "legacy")
	if err != nil || legacy.SchemaVersion != 0 || !bytes.Contains(legacy.LegacyContent, []byte("legacy-preserved")) {
		t.Fatal("legacy data was reinterpreted", legacy, err)
	}
	if _, err := s.SaveInput(ctx, f.session, f.wid, "legacy", creation.InputWrite{ExpectedRevision: "1", Mode: "guided", Content: creativeInput("replacement")}); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("legacy silently overwritten", err)
	}
	draft, err := s.SaveInput(ctx, f.session, f.wid, "scoped", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput("private scope")})
	if err != nil {
		t.Fatal(err)
	}
	forged := f.session
	forged.UserID = identity.NewID()
	if _, err := s.GetInput(ctx, forged, f.wid, draft.ID); err == nil {
		t.Fatal("forged account read body")
	}
	if _, err := s.GetInput(ctx, f.session, identity.NewID(), draft.ID); err == nil {
		t.Fatal("foreign workspace read body")
	}
	if _, err := f.db.Exec(`UPDATE creative_drafts SET revision=revision+1 WHERE id=$1`, draft.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetInput(ctx, f.session, f.wid, draft.ID); !errors.Is(err, creation.ErrUnavailable) {
		t.Fatal("ciphertext accepted under changed revision AAD", err)
	}
}

func TestConcurrentCreativeAutosavesHaveOneRevisionWinner(t *testing.T) {
	f := fixture(t)
	s := privateDraftService(t, f)
	ctx := context.Background()
	if _, err := s.SaveInput(ctx, f.session, f.wid, "race", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput("start")}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, prompt := range []string{"left", "right"} {
		wg.Add(1)
		go func(prompt string) {
			defer wg.Done()
			<-start
			_, err := s.SaveInput(ctx, f.session, f.wid, "race", creation.InputWrite{ExpectedRevision: "1", Mode: "advanced", Content: creativeInput(prompt)})
			results <- err
		}(prompt)
	}
	close(start)
	wg.Wait()
	close(results)
	passed, conflicts := 0, 0
	for err := range results {
		if err == nil {
			passed++
		} else if errors.Is(err, identity.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflicts != 1 {
		t.Fatal("autosaves overwrote each other", passed, conflicts)
	}
	got, err := s.GetInput(ctx, f.session, f.wid, "race")
	if err != nil || got.Revision != "2" {
		t.Fatal(got, err)
	}
}

func TestPrivateDraftBodyFailureRollsBackMetadataAndMissingKeyFailsClosed(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if _, err := f.creation.SaveInput(ctx, f.session, f.wid, "no-key", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput("never plaintext")}); !errors.Is(err, creation.ErrUnavailable) {
		t.Fatal("missing key did not fail closed", err)
	}
	s := privateDraftService(t, f)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_draft_body() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected body failure'; END $$; CREATE TRIGGER reject_body BEFORE INSERT OR UPDATE ON creative_draft_bodies FOR EACH ROW EXECUTE FUNCTION reject_draft_body()`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveInput(ctx, f.session, f.wid, "rollback", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creativeInput("atomic body")}); err == nil {
		t.Fatal("body failure accepted")
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM creative_drafts WHERE id IN ('rollback','no-key')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed body write left metadata", count, err)
	}
}

func TestLegacyDraftWriterCannotCreateOrChangePlaintextRows(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if _, err := f.db.Exec(`INSERT INTO creative_drafts(workspace_id,user_id,id,mode,content,revision) VALUES($1,$2,'legacy-locked','guided','{"prompt":"historical"}',1)`, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id       string
		revision int64
	}{{"legacy-locked", 1}, {"new-plaintext", 0}} {
		if _, err := f.creation.SaveDraft(ctx, f.session, f.wid, tc.id, "advanced", []byte(`{"prompt":"must-not-persist"}`), tc.revision); !errors.Is(err, identity.ErrConflict) {
			t.Errorf("legacy writer accepted %s: %v", tc.id, err)
		}
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM creative_drafts WHERE id='new-plaintext' OR content->>'prompt'='must-not-persist'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("legacy writer changed plaintext", count, err)
	}
}
