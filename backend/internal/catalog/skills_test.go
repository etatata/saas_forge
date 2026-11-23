package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
)

// T38: missing capability, tier price and enabled-locale copy block publication;
// drafts stay previewable in the console, and after repair only new requests see the new version.
func TestSkillPublishGateListsEveryMissingItemThenPublishes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	merchant, wid := f.merchant("merchant@example.test")
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true})
	f.chain(admin, catalogtest.Chain{Capability: "script.generate"})

	draft := zhDraft()
	draft.Workflow = nil
	draft.Capabilities = []string{"video.image_to_video", "script.generate"}
	draft.Display = map[string]SkillDisplay{"zh-CN": {Name: "营销视频"}}
	draft.Confirmations = nil
	created, err := f.svc.CreateSkill(ctx, admin, "marketing_demo", draft)
	if err != nil {
		t.Fatal(err)
	}
	if created.Skill.Publication != "unpublished" || created.Latest.State != "draft" || created.Published != nil || created.Skill.Revision != "1" {
		t.Fatalf("new skill must be an unpublished draft: %#v", created)
	}

	preview, err := f.svc.PreviewSkill(ctx, admin, created.Skill.ID, created.Latest.ID)
	if err != nil {
		t.Fatal("draft must stay previewable in the console:", err)
	}
	if preview.Readiness.Publishable || len(preview.Locales) != 1 || preview.Locales[0].Name != "营销视频" {
		t.Fatalf("preview should render the draft and report it unpublishable: %#v", preview)
	}

	_, err = f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	if !errors.Is(err, ErrPublishBlocked) {
		t.Fatal("incomplete draft was published:", err)
	}
	want := []string{
		"workflow_missing:", "copy_missing:zh-CN.description", "confirmations_missing:",
		"capability_unpublished:script.generate", "route_missing:script.generate", "tier_price_missing:script.generate",
		"route_missing:video.image_to_video", "tier_price_missing:video.image_to_video",
	}
	got := missingSet(err)
	for _, item := range want {
		if !got[item] {
			t.Errorf("missing item %q not reported; got %v", item, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected missing items: %v", got)
	}
	if len(preview.Readiness.Missing) != len(want) {
		t.Errorf("preview readiness must list the same items: %#v", preview.Readiness.Missing)
	}
	if _, err := f.svc.PublishedSkill(ctx, merchant, wid, created.Skill.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("merchant read an unpublished skill:", err)
	}
	if _, err := f.svc.PublishedSkillVersion(ctx, merchant, wid, created.Latest.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("merchant read a draft version:", err)
	}

	// Repair: routes and tier prices come from the 5.3/5.6 fixtures, copy from a new draft version.
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	f.chain(admin, catalogtest.Chain{Capability: "script.generate", CapabilityPublished: true, Route: true, Price: true})
	fixed := zhDraft()
	fixed.Capabilities = []string{"video.image_to_video", "script.generate"}
	saved, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, created.Skill.Revision, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Latest.Version != 2 || saved.Latest.State != "draft" || saved.Skill.Revision != "2" {
		t.Fatalf("editing a draft must append a new draft version: %#v", saved)
	}
	if _, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, saved.Skill.Revision, created.Latest.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("superseded draft version was publishable:", err)
	}
	published, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, saved.Skill.Revision, saved.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if published.Published == nil || published.Published.Version != 2 || published.Skill.Publication != "published" || len(published.Publications) != 1 {
		t.Fatalf("publication not recorded: %#v", published)
	}
	p := published.Publications[0]
	if p.FromVersion != nil || p.ToVersion != 2 || p.PublishedBy != admin.UserID || p.PublishedByEmail == nil || *p.PublishedByEmail != admin.Email {
		t.Fatalf("publication record must keep operator and versions: %#v", p)
	}
	first, err := f.svc.PublishedSkill(ctx, merchant, wid, created.Skill.ID)
	if err != nil || first.Version != 2 || first.VersionID != saved.Latest.ID {
		t.Fatalf("merchant must read the published version: %#v %v", first, err)
	}

	// A later draft stays private; publishing it moves new requests while the exact old version stays readable.
	next := fixed
	next.Display = map[string]SkillDisplay{"zh-CN": {Name: "营销视频 Pro", Description: "新版说明。"}}
	v3, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, published.Skill.Revision, next)
	if err != nil {
		t.Fatal(err)
	}
	if v3.Skill.Publication != "changed" {
		t.Fatalf("pending draft over a published version must be flagged: %#v", v3.Skill)
	}
	if got, err := f.svc.PublishedSkill(ctx, merchant, wid, created.Skill.ID); err != nil || got.Version != 2 {
		t.Fatalf("unpublished draft leaked to merchants: %#v %v", got, err)
	}
	if _, err := f.svc.PublishedSkillVersion(ctx, merchant, wid, v3.Latest.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("draft version id resolved for a merchant:", err)
	}
	if _, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, v3.Skill.Revision, v3.Latest.ID); err != nil {
		t.Fatal(err)
	}
	current, err := f.svc.PublishedSkill(ctx, merchant, wid, created.Skill.ID)
	if err != nil || current.Version != 3 || current.Locales[0].Name != "营销视频 Pro" {
		t.Fatalf("new requests must see only the new version: %#v %v", current, err)
	}
	old, err := f.svc.PublishedSkillVersion(ctx, merchant, wid, saved.Latest.ID)
	if err != nil || old.Version != 2 || old.Locales[0].Name != "营销视频" {
		t.Fatalf("exact old references must not be rewritten: %#v %v", old, err)
	}
	detail, err := f.svc.Skill(ctx, admin, created.Skill.ID)
	if err != nil || len(detail.Publications) != 2 || *detail.Publications[0].FromVersion != 2 || detail.Publications[0].ToVersion != 3 {
		t.Fatalf("second publication must record before and after versions: %#v %v", detail.Publications, err)
	}
}

func TestEnabledEnglishRequiresEnglishCopyBeforePublishing(t *testing.T) {
	f := newFixture(t, "zh-CN", "en")
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, admin, "marketing_bilingual", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	got := missingSet(err)
	for _, item := range []string{"copy_missing:en.name", "copy_missing:en.description", "copy_missing:en.inputs.prompt", "copy_missing:en.confirmations.script"} {
		if !got[item] {
			t.Errorf("missing English copy %q not reported: %v", item, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("only English copy should be missing: %v", got)
	}

	// The same chinese-only draft is publishable while only zh-CN is enabled.
	zhOnly, err := newCatalogService(f.transactions, Config{Now: f.svc.now})
	if err != nil {
		t.Fatal(err)
	}
	if preview, err := zhOnly.PreviewSkill(ctx, admin, created.Skill.ID, created.Latest.ID); err != nil || !preview.Readiness.Publishable {
		t.Fatalf("zh-CN only platform must accept zh-CN copy: %#v %v", preview.Readiness, err)
	}

	bilingual := zhDraft()
	bilingual.Display["en"] = SkillDisplay{Name: "Marketing video", Description: "Turn selling points into a short video."}
	bilingual.Inputs[0].Labels["en"] = "Prompt"
	bilingual.Confirmations[0].Labels["en"] = "Confirm script"
	saved, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, created.Skill.Revision, bilingual)
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, saved.Skill.Revision, saved.Latest.ID)
	if err != nil || published.Published == nil || published.Published.Version != 2 {
		t.Fatalf("complete bilingual draft must publish: %#v %v", published, err)
	}
}

func TestExecutionRuleMustBeARegisteredWorkflow(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	for _, workflow := range []string{"custom_script", "bash -c 'curl x'", ""} {
		draft := zhDraft()
		draft.Workflow = &workflow
		if _, err := f.svc.CreateSkill(ctx, admin, "scripted_skill", draft); !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("workflow %q accepted: %v", workflow, err)
		}
	}
	created, err := f.svc.CreateSkill(ctx, admin, "legacy_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	// A version naming a workflow later removed from the code registry cannot be published.
	version := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at)
 SELECT $1,skill_id,2,'retired_flow',display,inputs,confirmations,created_by,created_at FROM platform_skill_versions WHERE id=$2`, version, created.Latest.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) SELECT $1,capability_id,position FROM platform_skill_version_capabilities WHERE skill_version_id=$2`, version, created.Latest.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE platform_skills SET latest_version=2,revision=revision+1 WHERE id=$1`, created.Skill.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.PublishSkill(ctx, admin, created.Skill.ID, "2", version)
	if got := missingSet(err); !got["workflow_unregistered:retired_flow"] || len(got) != 1 {
		t.Fatalf("unregistered workflow must block publication: %v %v", got, err)
	}
	options, err := f.svc.SkillOptions(ctx, admin)
	if err != nil || len(options.Workflows) != 1 || options.Workflows[0].Key != "marketing_video" || len(options.EnabledLocales) != 1 || options.EnabledLocales[0] != "zh-CN" {
		t.Fatalf("M1 registers only the marketing video workflow and zh-CN: %#v %v", options, err)
	}
}

func TestStaleExpectedRevisionConflictsAndConcurrentPublishHasOneWinner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, admin, "race_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, "7", zhDraft()); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale draft save accepted:", err)
	}
	var wg sync.WaitGroup
	results := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, results[i] = f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, err := range results {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, identity.ErrConflict):
			t.Fatal("concurrent publish failed unexpectedly:", err)
		}
	}
	var publications int
	if err := f.db.QueryRow(`SELECT count(*) FROM platform_catalog_publications WHERE object_id=$1`, created.Skill.ID).Scan(&publications); err != nil {
		t.Fatal(err)
	}
	if wins != 1 || publications != 1 {
		t.Fatalf("concurrent publish must have one winner: wins=%d publications=%d", wins, publications)
	}
	if _, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, created.Skill.Revision, zhDraft()); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("draft saved against the pre-publication revision:", err)
	}
}

func TestCatalogPermissionsAreCheckedOnEveryCall(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	publisher := f.publisher()
	reader := f.admin("reader@example.test", identity.PermissionCatalogRead)
	configurer := f.admin("configurer@example.test", identity.PermissionCatalogRead, identity.PermissionCatalogConfigure)
	none := f.admin("none@example.test")
	merchant, _ := f.merchant("merchant@example.test")
	f.chain(publisher, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, configurer, "permission_skill", zhDraft())
	if err != nil {
		t.Fatal("catalog.configure must create drafts:", err)
	}
	if _, err := f.svc.ListSkills(ctx, reader, SkillQuery{}); err != nil {
		t.Fatal("catalog.read must list:", err)
	}
	if _, err := f.svc.PreviewSkill(ctx, reader, created.Skill.ID, created.Latest.ID); err != nil {
		t.Fatal("catalog.read must preview drafts:", err)
	}
	for name, call := range map[string]func() error{
		"reader create": func() error { _, err := f.svc.CreateSkill(ctx, reader, "other_skill", zhDraft()); return err },
		"reader edit": func() error {
			_, err := f.svc.SaveSkillDraft(ctx, reader, created.Skill.ID, created.Skill.Revision, zhDraft())
			return err
		},
		"reader publish": func() error {
			_, err := f.svc.PublishSkill(ctx, reader, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
			return err
		},
		"configurer publish": func() error {
			_, err := f.svc.PublishSkill(ctx, configurer, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
			return err
		},
		"no permission list": func() error { _, err := f.svc.ListSkills(ctx, none, SkillQuery{}); return err },
		"merchant list":      func() error { _, err := f.svc.ListSkills(ctx, merchant, SkillQuery{}); return err },
	} {
		if err := call(); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("%s: want forbidden, got %v", name, err)
		}
	}
	// Permissions are re-read from the account on every call, not taken from the session.
	if _, err := f.db.Exec(`UPDATE admin_users SET permissions='[]'::jsonb WHERE id=$1`, reader.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ListSkills(ctx, reader, SkillQuery{}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("revoked catalog.read still listed skills:", err)
	}
	var published bool
	if err := f.db.QueryRow(`SELECT published_version_id IS NOT NULL FROM platform_skills WHERE id=$1`, created.Skill.ID).Scan(&published); err != nil || published {
		t.Fatal("refused publish changed state", err)
	}
}

func TestCatalogAuditCommitsInTheSameTransaction(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	created, err := f.svc.CreateSkill(ctx, admin, "audited_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	var actor, target, details string
	if err := f.db.QueryRow(`SELECT actor_id::text,target_id::text,details::text FROM identity_audit WHERE identity_domain='admin' AND action='catalog_skill_created'`).Scan(&actor, &target, &details); err != nil {
		t.Fatal("creation audit missing:", err)
	}
	if actor != admin.UserID || target != created.Skill.ID {
		t.Fatalf("audit must name the operator and skill: %s %s %s", actor, target, details)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_catalog_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.action IN ('catalog_skill_published','catalog_skill_draft_saved','catalog_skill_created') THEN RAISE EXCEPTION 'audit unavailable'; END IF; RETURN NEW; END $$;
CREATE TRIGGER fail_catalog_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION fail_catalog_audit();`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID); err == nil {
		t.Fatal("publish succeeded without its audit")
	}
	if _, err := f.svc.SaveSkillDraft(ctx, admin, created.Skill.ID, created.Skill.Revision, zhDraft()); err == nil {
		t.Fatal("draft saved without its audit")
	}
	if _, err := f.svc.CreateSkill(ctx, admin, "unaudited_skill", zhDraft()); err == nil {
		t.Fatal("skill created without its audit")
	}
	var state string
	var revision, latest, publications, skills int
	var pointer bool
	if err := f.db.QueryRow(`SELECT v.state,s.revision,s.latest_version,s.published_version_id IS NOT NULL,(SELECT count(*) FROM platform_catalog_publications WHERE object_kind='skill'),(SELECT count(*) FROM platform_skills)
 FROM platform_skills s JOIN platform_skill_versions v ON v.skill_id=s.id AND v.version=1 WHERE s.id=$1`, created.Skill.ID).Scan(&state, &revision, &latest, &pointer, &publications, &skills); err != nil {
		t.Fatal(err)
	}
	if state != "draft" || revision != 1 || latest != 1 || pointer || publications != 0 || skills != 1 {
		t.Fatalf("failed audit must roll back the change: state=%s revision=%d latest=%d pointer=%v publications=%d skills=%d", state, revision, latest, pointer, publications, skills)
	}
	if _, err := f.db.Exec(`DROP TRIGGER fail_catalog_audit ON identity_audit`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT details->>'toVersion' FROM identity_audit WHERE action='catalog_skill_published' AND target_id=$1`, created.Skill.ID).Scan(&details); err != nil || details != "1" {
		t.Fatalf("publish audit must record the version: %q %v", details, err)
	}
}

func TestSkillListSearchesAndFiltersByPublicationState(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	live, err := f.svc.CreateSkill(ctx, admin, "live_marketing", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PublishSkill(ctx, admin, live.Skill.ID, live.Skill.Revision, live.Latest.ID); err != nil {
		t.Fatal(err)
	}
	*f.now = f.now.Add(time.Minute)
	draft := zhDraft()
	draft.Display = map[string]SkillDisplay{"zh-CN": {Name: "门店探店"}}
	if _, err := f.svc.CreateSkill(ctx, admin, "store_visit", draft); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateSkill(ctx, admin, "store_visit", draft); !errors.Is(err, ErrCodeTaken) {
		t.Fatal("duplicate code accepted:", err)
	}
	for _, c := range []struct {
		query SkillQuery
		codes []string
	}{
		{SkillQuery{}, []string{"store_visit", "live_marketing"}},
		{SkillQuery{Search: "探店"}, []string{"store_visit"}},
		{SkillQuery{Search: "LIVE_"}, []string{"live_marketing"}},
		{SkillQuery{Publication: "published"}, []string{"live_marketing"}},
		{SkillQuery{Publication: "unpublished"}, []string{"store_visit"}},
		{SkillQuery{Search: "%"}, nil},
	} {
		page, err := f.svc.ListSkills(ctx, admin, c.query)
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, item := range page.Items {
			codes = append(codes, item.Code)
		}
		if len(codes) != len(c.codes) || (len(codes) > 0 && codes[0] != c.codes[0]) {
			t.Errorf("query %#v: got %v want %v", c.query, codes, c.codes)
		}
	}
	page, err := f.svc.ListSkills(ctx, admin, SkillQuery{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.PageInfo.NextCursor == nil {
		t.Fatalf("first page: %#v %v", page, err)
	}
	rest, err := f.svc.ListSkills(ctx, admin, SkillQuery{Limit: 1, Cursor: *page.PageInfo.NextCursor})
	if err != nil || len(rest.Items) != 1 || rest.Items[0].Code != "live_marketing" || rest.PageInfo.NextCursor != nil {
		t.Fatalf("second page: %#v %v", rest, err)
	}
	if _, err := f.svc.ListSkills(ctx, admin, SkillQuery{Publication: "everything"}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("unknown filter accepted:", err)
	}
}

func TestVerificationRecordsAreAppendOnlyAndStatusReportsTemplateDependencies(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	ids := f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	input := VerificationInput{ObjectKind: "capability", ObjectID: ids.CapabilityID, Capability: "video.image_to_video", Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", Model: "wan2.7-i2v-2026-04-25", RequestID: "req-real-1", ExternalID: "task-real-1", InputSpec: json.RawMessage(`{"duration":2,"resolution":"720P"}`), OutputSpec: json.RawMessage(`{"width":1106,"height":832,"duration":2.02}`), RecoverySpec: json.RawMessage(`{"query":true,"cancel":false}`), Usage: json.RawMessage(`{"video_seconds":"2"}`), Cost: json.RawMessage(`{"status":"unknown"}`), State: "verified", EvidenceRef: "docs/development/evidence/2026-11-09-bailian-provider/real-smoke.log"}
	recorded, err := f.svc.RecordVerification(ctx, admin, input)
	if err != nil || recorded.ExternalID != input.ExternalID {
		t.Fatalf("verification record failed: %#v %v", recorded, err)
	}
	items, err := f.svc.ListVerifications(ctx, admin, input.Capability)
	if err != nil || len(items) != 1 || items[0].RequestID != input.RequestID {
		t.Fatalf("verification read failed: %#v %v", items, err)
	}
	if _, err := f.db.Exec(`UPDATE platform_catalog_verifications SET external_id='changed' WHERE id=$1`, recorded.ID); err == nil {
		t.Fatal("verification history was mutable")
	}
	created, err := f.svc.CreateSkill(ctx, admin, "dependent_skill", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.svc.PublishSkill(ctx, admin, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.template(admin, "dependent_template", created.Skill.ID, published.Published.ID)
	stopped, err := f.svc.SetSkillStatus(ctx, admin, created.Skill.ID, "disabled", "供应商验证窗口关闭")
	if err != nil || stopped.Status != "disabled" || len(stopped.Dependencies) != 1 || stopped.Dependencies[0].Code != "dependent_template" {
		t.Fatalf("disable dependency result: %#v %v", stopped, err)
	}
	merchant, wid := f.merchant("status-merchant@example.test")
	if _, err := f.svc.PublishedSkill(ctx, merchant, wid, created.Skill.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("disabled skill remained merchant-visible: %v", err)
	}
	restored, err := f.svc.SetSkillStatus(ctx, admin, created.Skill.ID, "active", "验证恢复")
	if err != nil || restored.Status != "active" {
		t.Fatalf("restore failed: %#v %v", restored, err)
	}
	emergency, err := f.svc.SetSkillStatus(ctx, admin, created.Skill.ID, "emergency_stopped", "安全事件")
	if err != nil || emergency.Status != "emergency_stopped" || len(emergency.Dependencies) != 1 {
		t.Fatalf("emergency stop failed: %#v %v", emergency, err)
	}
}

func TestVerificationAndStatusRequireCurrentAdminPermissionsAndAuditRollback(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.publisher()
	reader := f.admin("catalog-status-reader@example.test", identity.PermissionCatalogRead)
	ids := f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	in := VerificationInput{ObjectKind: "capability", ObjectID: ids.CapabilityID, Capability: "video.image_to_video", Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", Model: "wan2.7", RequestID: "req-permission", ExternalID: "task-permission", InputSpec: json.RawMessage(`{}`), OutputSpec: json.RawMessage(`{}`), RecoverySpec: json.RawMessage(`{}`), Usage: json.RawMessage(`{}`), Cost: json.RawMessage(`{}`), State: "verified", EvidenceRef: "evidence"}
	if _, err := f.svc.RecordVerification(ctx, reader, in); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("reader recorded verification: %v", err)
	}
	if _, err := f.svc.SetSkillStatus(ctx, reader, ids.CapabilityID, "disabled", "no"); !errors.Is(err, identity.ErrNotFound) && !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("reader changed status: %v", err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_verification_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='catalog_verification_recorded' THEN RAISE EXCEPTION 'audit unavailable'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_verification_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION fail_verification_audit();`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RecordVerification(ctx, admin, in); err == nil {
		t.Fatal("verification succeeded without audit")
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM platform_catalog_verifications WHERE request_id=$1`, in.RequestID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed audit left verification: %d %v", count, err)
	}
}
