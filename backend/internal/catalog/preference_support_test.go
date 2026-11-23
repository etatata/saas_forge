package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type preferenceSkillReader struct {
	facts.SkillReader
	plan         MarketingPlan
	prices       map[string]TierPriceSnapshot
	capabilities []string
}

func (s preferenceSkillReader) ReadPublishedSkillVersion(_ context.Context, id string) (facts.SkillVersion, bool, error) {
	return facts.SkillVersion{SkillID: "88888888-8888-4888-8888-888888888888", VersionID: id, Code: "marketing_video", Name: "合成营销", Workflow: "marketing_video"}, true, nil
}
func (s preferenceSkillReader) ReadMarketingPlanVersion(context.Context, string) (facts.MarketingPlanRecord, error) {
	codes := s.capabilities
	if codes == nil {
		codes = []string{"script.generate", "image.generate", "video.image_to_video"}
	}
	return facts.MarketingPlanRecord{Plan: &s.plan, Capabilities: codes}, nil
}
func (s preferenceSkillReader) LockPublishedTier(context.Context, string) error { return nil }
func (s preferenceSkillReader) ReadPublishedTier(_ context.Context, id string) (facts.TierPriceSnapshot, error) {
	return s.prices[id], nil
}

func TestPreferenceSupportReturnedByPublicDraftSkillSelection(t *testing.T) {
	p, prices := preferencePlanFixture()
	out, err := (&Service{}).DraftSkillTx(context.Background(), preferenceSkillReader{plan: p, prices: prices}, "66666666-6666-4666-8666-666666666666")
	if err != nil || out.PreferenceSupport == nil || out.PreferenceSupport.Status != "supported" {
		t.Fatal("public selection lost computed support", out, err)
	}
}

func preferencePlanFixture() (MarketingPlan, map[string]TierPriceSnapshot) {
	p := MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 1, MaxKeyframes: 1, ScriptTierID: "11111111-1111-4111-8111-111111111111", KeyframeTierID: "22222222-2222-4222-8222-222222222222", VideoTierID: "33333333-3333-4333-8333-333333333333"}
	prices := map[string]TierPriceSnapshot{}
	for _, r := range MarketingPlanTiers(p) {
		prices[r.TierID] = TierPriceSnapshot{TierID: r.TierID, CapabilityVersionID: "44444444-4444-4444-8444-444444444444", TierVersionID: "55555555-5555-4555-8555-555555555555", CapabilityCode: r.CapabilityCode, Unit: map[string]string{"script": "request", "keyframe": "image", "video": "second"}[r.Stage]}
	}
	executionPricesForTest(prices)
	return p, prices
}

func TestPreferenceSupportUsesConfirmedPlanAndBindsExactConstraintVersions(t *testing.T) {
	p, prices := preferencePlanFixture()
	view := BuildPreferenceSupport("66666666-6666-4666-8666-666666666666", &p, prices)
	if view.Status != "supported" || len(view.Combinations) != 1 || view.Combinations[0].AspectRatio != "9:16" || view.Combinations[0].Duration != "6s" || view.Combinations[0].Resolution != "720p" || len(view.Digest) != 64 || len(view.Sources) != 3 {
		t.Fatal("current exact plan support unavailable or broadened", view)
	}
	if again := BuildPreferenceSupport(view.SkillVersionID, &p, prices); !reflect.DeepEqual(view, again) {
		t.Fatal("unstable support view", again)
	}
	changed := prices[p.VideoTierID]
	changed.TierVersionID = "77777777-7777-4777-8777-777777777777"
	prices[p.VideoTierID] = changed
	if next := BuildPreferenceSupport(view.SkillVersionID, &p, prices); next.Digest == view.Digest {
		t.Fatal("version drift retained old support proof")
	}
	raw, _ := json.Marshal(view)
	for _, forbidden := range []string{"creditsPerUnit", "accountRef", "provider", "model", "capabilitySpec"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatal("private execution or price field exposed", forbidden)
		}
	}
}

func TestPreferenceSupportNeverInventsKnownOptionsForUnknownOrInvalidConfiguration(t *testing.T) {
	for _, kind := range []string{"plan_missing", "version_missing", "tier_missing", "constraints_unknown", "plan_unsupported"} {
		t.Run(kind, func(t *testing.T) {
			p, prices := preferencePlanFixture()
			version := "66666666-6666-4666-8666-666666666666"
			plan := &p
			switch kind {
			case "plan_missing":
				plan = nil
			case "version_missing":
				version = ""
			case "tier_missing":
				delete(prices, p.VideoTierID)
			case "constraints_unknown":
				item := prices[p.VideoTierID]
				item.CapabilitySpec = json.RawMessage(`{}`)
				prices[p.VideoTierID] = item
			case "plan_unsupported":
				p.DurationMs = "6001"
			}
			view := BuildPreferenceSupport(version, plan, prices)
			if view.Status == "supported" || len(view.Combinations) != 0 || view.Digest != "" {
				t.Fatal("invented executable support", view)
			}
		})
	}
}

func TestPreferenceSupportCannotAdvertiseCapabilityOutsideSkill(t *testing.T) {
	p, prices := preferencePlanFixture()
	out, err := (&Service{}).DraftSkillTx(context.Background(), preferenceSkillReader{plan: p, prices: prices, capabilities: []string{"script.generate"}}, "66666666-6666-4666-8666-666666666666")
	if err != nil || out.PreferenceSupport == nil || out.PreferenceSupport.Status == "supported" || out.PreferenceSupport.Digest != "" {
		t.Fatal("support exceeded published skill capabilities", out, err)
	}
}
