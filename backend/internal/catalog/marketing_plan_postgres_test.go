package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/kernel"
)

func TestMarketingPlanPersistsWithItsSkillVersionAndCannotRewriteHistory(t *testing.T) {
	f := newFixture(t)
	actor := f.publisher()
	ctx := context.Background()
	draft := zhDraft()
	draft.Capabilities = []string{}
	draft.MarketingPlan = &MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: "11111111-1111-1111-1111-111111111111", KeyframeTierID: "22222222-2222-2222-2222-222222222222", VideoTierID: "33333333-3333-3333-3333-333333333333"}
	created, err := f.svc.CreateSkill(ctx, actor, "configured_marketing", draft)
	if err != nil {
		t.Fatal(err)
	}
	if created.Latest.MarketingPlan == nil || created.Latest.MarketingPlan.MaxKeyframes != 4 {
		t.Fatal("saved skill lost marketing quantity plan")
	}
	draft.MarketingPlan.MaxKeyframes = 6
	next, err := f.svc.SaveSkillDraft(ctx, actor, created.Skill.ID, created.Skill.Revision, draft)
	if err != nil || next.Latest.MarketingPlan == nil || next.Latest.MarketingPlan.MaxKeyframes != 6 {
		t.Fatal(next, err)
	}
	prior, err := f.svc.PreviewSkill(ctx, actor, created.Skill.ID, created.Latest.ID)
	if err != nil || prior.Version.MarketingPlan == nil || prior.Version.MarketingPlan.MaxKeyframes != 4 {
		t.Fatal("old version changed", prior, err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skill_versions SET marketing_plan='{}' WHERE id=$1`, created.Latest.ID); err == nil {
		t.Fatal("stored plan rewritten in place")
	}
}

func TestMarketingPlanPublicationChecksRealPublishedPricesAndDeclaredCapabilities(t *testing.T) {
	f := newFixture(t)
	actor := f.publisher()
	ctx := context.Background()
	refs := map[string]catalogtest.ChainIDs{}
	for _, item := range []struct{ stage, code, unit string }{{"script", "script.generate", "request"}, {"keyframe", "image.generate", "image"}, {"video", "video.image_to_video", "second"}} {
		spec := json.RawMessage(`{}`)
		if item.stage == "keyframe" {
			spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		refs[item.stage] = f.chain(actor, catalogtest.Chain{Capability: item.code, CapabilitySpec: catalogtest.ExecutionSpec(item.code), TierSpec: spec, Unit: item.unit, CapabilityPublished: true, Route: true, Price: true})
	}
	draft := zhDraft()
	draft.Capabilities = []string{"script.generate", "image.generate", "video.image_to_video"}
	draft.MarketingPlan = &MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: refs["script"].TierID, KeyframeTierID: refs["keyframe"].TierID, VideoTierID: refs["video"].TierID}
	created, err := f.svc.CreateSkill(ctx, actor, "plan_prices", draft)
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.svc.PublishSkill(ctx, actor, created.Skill.ID, created.Skill.Revision, created.Latest.ID)
	if err != nil || published.Published.MarketingPlan == nil {
		t.Fatal(published, err)
	}
	if published.Published.MarketingPlan.VoiceTierID != nil {
		t.Fatal("uploaded audio published with a speech tier")
	}
	t.Run("AI speech requires a published tier", func(t *testing.T) {
		f.chain(actor, catalogtest.Chain{Capability: "speech.synthesize"})
		voiceDraft := draft
		voicePlan := *draft.MarketingPlan
		voiceTier := kernel.NewID()
		voicePlan.VoiceTierID = &voiceTier
		voicePlan.MaxVoiceCharacters = 120
		voiceDraft.MarketingPlan = &voicePlan
		voiceDraft.Capabilities = append(slices.Clone(draft.Capabilities), "speech.synthesize")
		candidate, err := f.svc.SaveSkillDraft(ctx, actor, created.Skill.ID, published.Skill.Revision, voiceDraft)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.svc.PublishSkill(ctx, actor, created.Skill.ID, candidate.Skill.Revision, candidate.Latest.ID)
		var blocked *PublishBlockedError
		if !errors.As(err, &blocked) || !slices.ContainsFunc(blocked.Missing, func(item MissingItem) bool {
			return item.Code == "marketing_plan_tier_unavailable" && item.Field == "voice"
		}) {
			t.Fatalf("missing AI speech tier did not block publication: %v", err)
		}
		current, err := f.svc.Skill(ctx, actor, created.Skill.ID)
		if err != nil || current.Published == nil || current.Published.ID != published.Published.ID || current.Published.MarketingPlan == nil || current.Published.MarketingPlan.VoiceTierID != nil {
			t.Fatal("AI speech draft changed the published uploaded audio branch")
		}
		published = current
	})
	draft.Capabilities = []string{"video.image_to_video"}
	next, err := f.svc.SaveSkillDraft(ctx, actor, created.Skill.ID, published.Skill.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishSkill(ctx, actor, created.Skill.ID, next.Skill.Revision, next.Latest.ID); err == nil {
		t.Fatal("unlisted plan capability published")
	}
}

func TestMarketingPlanPublicationRejectsCrossStageTiersWithoutChangingPublishedVersion(t *testing.T) {
	f := newFixture(t)
	actor := f.publisher()
	ctx := context.Background()
	refs := map[string]catalogtest.ChainIDs{}
	for _, code := range []string{"script.generate", "image.generate", "video.image_to_video"} {
		spec := json.RawMessage(`{}`)
		if code == "image.generate" {
			spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		refs[code] = f.chain(actor, catalogtest.Chain{Capability: code, CapabilitySpec: catalogtest.ExecutionSpec(code), TierSpec: spec, Unit: "request", CapabilityPublished: true, Route: true, Price: true})
	}
	draft := zhDraft()
	draft.Capabilities = []string{"script.generate", "image.generate", "video.image_to_video"}
	plan := MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: refs["script.generate"].TierID, KeyframeTierID: refs["image.generate"].TierID, VideoTierID: refs["video.image_to_video"].TierID}
	draft.MarketingPlan = &plan
	current, err := f.svc.CreateSkill(ctx, actor, "stage_publication", draft)
	if err != nil {
		t.Fatal(err)
	}
	current, err = f.svc.PublishSkill(ctx, actor, current.Skill.ID, current.Skill.Revision, current.Latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	publishedID := current.Published.ID
	for _, stage := range []string{"script", "keyframe", "video"} {
		t.Run(stage, func(t *testing.T) {
			wrong := plan
			switch stage {
			case "script":
				wrong.ScriptTierID = plan.VideoTierID
			case "keyframe":
				wrong.KeyframeTierID = plan.ScriptTierID
			case "video":
				wrong.VideoTierID = plan.KeyframeTierID
			}
			draft.MarketingPlan = &wrong
			next, e := f.svc.SaveSkillDraft(ctx, actor, current.Skill.ID, current.Skill.Revision, draft)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.svc.PublishSkill(ctx, actor, next.Skill.ID, next.Skill.Revision, next.Latest.ID); !errors.Is(e, ErrPublishBlocked) {
				t.Fatal("cross-stage configuration published", e)
			}
			current, e = f.svc.Skill(ctx, actor, next.Skill.ID)
			if e != nil {
				t.Fatal(e)
			}
			if current.Published == nil || current.Published.ID != publishedID || current.Latest.State != "draft" {
				t.Fatal("blocked publication changed active version", current)
			}
		})
	}
}
