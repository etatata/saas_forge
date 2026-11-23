package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
)

// Decode the row payload so the first regression fails on a lost public source,
// rather than relying on a field that the implementation has not added yet.
func productionProfileSelectionRow(t *testing.T, version, name string) facts.SkillVersion {
	t.Helper()
	row := facts.SkillVersion{SkillID: "skill", VersionID: version, Code: "marketing_video", Name: "营销", Workflow: "marketing_video"}
	profile := StaticProductProfile()
	profile.Name = name
	raw, err := json.Marshal(map[string]any{"productionProfiles": []ProductionProfile{profile}})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestDraftSkillKeepsProductionProfilesFromExactPublishedVersion(t *testing.T) {
	old := productionProfileSelectionRow(t, "old", "原静物规范")
	current := productionProfileSelectionRow(t, "current", "新静物规范")
	store := skillFactsMemory{current: map[string]facts.SkillVersion{"marketing_video": current}, versions: map[string]facts.SkillVersion{"old": old}}
	for _, tc := range []struct{ version, expected string }{{"old", "原静物规范"}, {"", "新静物规范"}} {
		out, err := (&Service{}).DraftSkillTx(context.Background(), store, tc.version)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		var view struct {
			Profiles []ProductionProfile `json:"productionProfiles"`
		}
		if err = json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		if !out.Available || len(view.Profiles) != 1 || view.Profiles[0].Name != tc.expected || view.Profiles[0].Key != StaticProductProfile().Key {
			t.Fatalf("published profile source lost or replaced by current head: %s", raw)
		}
	}
}

func TestLegacyDraftSkillDoesNotInventProductionProfile(t *testing.T) {
	row := facts.SkillVersion{SkillID: "skill", VersionID: "legacy", Code: "marketing_video", Name: "营销", Workflow: "marketing_video"}
	out, err := (&Service{}).DraftSkillTx(context.Background(), skillFactsMemory{versions: map[string]facts.SkillVersion{"legacy": row}}, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var view map[string]json.RawMessage
	if err = json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if _, present := view["productionProfiles"]; present {
		t.Fatalf("legacy selection gained a new profile: %s", raw)
	}
}

func TestDraftSkillRejectsUnregisteredPublishedProfileWithoutLegacyFallback(t *testing.T) {
	row := productionProfileSelectionRow(t, "invalid", "不可执行")
	profile := StaticProductProfile()
	profile.Visual = "unregistered"
	raw, err := json.Marshal(map[string]any{"productionProfiles": []ProductionProfile{profile}})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	out, err := (&Service{}).DraftSkillTx(context.Background(), skillFactsMemory{versions: map[string]facts.SkillVersion{"invalid": row}}, "invalid")
	if err == nil && out.Available {
		t.Fatal("unregistered profile was silently treated as a legacy executable skill")
	}
}

func TestPublishedProfileSelectionReadsExactStoredVersionAndHidesDraft(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	actor := f.publisher()
	f.chain(actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	legacy, err := f.svc.CreateSkill(ctx, actor, "marketing_video", zhDraft())
	if err != nil {
		t.Fatal(err)
	}
	legacy, err = f.svc.PublishSkill(ctx, actor, legacy.Skill.ID, legacy.Skill.Revision, legacy.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.svc.SaveSkillDraft(ctx, actor, legacy.Skill.ID, legacy.Skill.Revision, profileDraft(t, baselineProfileJSON))
	if err != nil {
		t.Fatal(err)
	}
	first, err = f.svc.PublishSkill(ctx, actor, first.Skill.ID, first.Skill.Revision, first.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	profile := StaticProductProfile()
	profile.Name = "新静物规范"
	raw, err := json.Marshal([]ProductionProfile{profile})
	if err != nil {
		t.Fatal(err)
	}
	current, err := f.svc.SaveSkillDraft(ctx, actor, first.Skill.ID, first.Skill.Revision, profileDraft(t, string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	current, err = f.svc.PublishSkill(ctx, actor, current.Skill.ID, current.Skill.Revision, current.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := f.svc.SaveSkillDraft(ctx, actor, current.Skill.ID, current.Skill.Revision, profileDraft(t, baselineProfileJSON))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	reader := catalogreadmodel.New(tx)
	for _, tc := range []struct{ version, name string }{{legacy.Published.ID, ""}, {first.Published.ID, "商品静物"}, {"", "新静物规范"}} {
		selected, e := f.svc.DraftSkillTx(ctx, reader, tc.version)
		if e != nil || !selected.Available {
			t.Fatal(selected, e)
		}
		if tc.name == "" {
			if selected.ProductionProfiles != nil {
				t.Fatal("legacy stored version acquired a profile")
			}
		} else if len(selected.ProductionProfiles) != 1 || selected.ProductionProfiles[0].Name != tc.name {
			t.Fatalf("exact stored profile lost or replaced: %+v", selected)
		}
	}
	selected, err := f.svc.DraftSkillTx(ctx, reader, draft.Latest.ID)
	if err != nil || selected.Available || selected.VersionID != nil || selected.ProductionProfiles != nil {
		t.Fatal("draft leaked into public selection", selected, err)
	}
	listed, err := f.svc.DraftSkillsTx(ctx, reader)
	if err != nil || len(listed) != 1 || len(listed[0].ProductionProfiles) != 1 || listed[0].ProductionProfiles[0].Name != "新静物规范" {
		t.Fatal("support list did not use published head", listed, err)
	}
}
