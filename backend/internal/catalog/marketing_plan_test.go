package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"testing"
)

// Dropping the versioned plan during draft normalization would silently remove
// the operator's quantity ceilings before any merchant can review them.
func TestMarketingPlanSurvivesNormalizationAndRejectsInvalidCeilings(t *testing.T) {
	const raw = `{"workflow":"marketing_video","marketingPlan":{"aspectRatio":"9:16","resolution":"720p","durationMs":"6000","maxShots":2,"maxKeyframes":4,"maxVoiceCharacters":120,"scriptTierId":"11111111-1111-1111-1111-111111111111","keyframeTierId":"22222222-2222-2222-2222-222222222222","videoTierId":"33333333-3333-3333-3333-333333333333","voiceTierId":"44444444-4444-4444-4444-444444444444"}}`
	var in SkillDraft
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	out, err := normalizeDraft(in)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var view map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &view); err != nil {
		t.Fatal(err)
	}
	if string(view["marketingPlan"]) == "null" || len(view["marketingPlan"]) == 0 {
		t.Fatal("published quantity plan lost by normalization")
	}
	for _, change := range []string{`"maxShots":0`, `"maxKeyframes":0`, `"maxVoiceCharacters":-1`, `"durationMs":"0"`, `"scriptTierId":"forged"`} {
		var fields map[string]any
		_ = json.Unmarshal([]byte(raw), &fields)
		var patch map[string]any
		_ = json.Unmarshal([]byte("{"+change+"}"), &patch)
		for key, value := range patch {
			fields["marketingPlan"].(map[string]any)[key] = value
		}
		body, _ := json.Marshal(fields)
		var invalid SkillDraft
		_ = json.Unmarshal(body, &invalid)
		if _, err = normalizeDraft(invalid); !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("invalid ceiling %s accepted: %v", change, err)
		}
	}
}

type marketingReadinessMemory struct {
	*adminMemory
	prices map[string]TierPriceSnapshot
}

func (m marketingReadinessMemory) ReadMarketingPlanTier(_ context.Context, id string) (TierPriceSnapshot, error) {
	if p, ok := m.prices[id]; ok {
		return p, nil
	}
	return TierPriceSnapshot{}, identity.ErrNotFound
}
func TestMarketingPlanPublicationRejectsForeignUnpublishedAndMismeteredTiers(t *testing.T) {
	m := newAdminMemory()
	v := m.versions[memoryVersionID]
	v.Capabilities = []string{"script.generate", "image.generate", "video.image_to_video"}
	v.MarketingPlan = &MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: "11111111-1111-1111-1111-111111111111", KeyframeTierID: "22222222-2222-2222-2222-222222222222", VideoTierID: "33333333-3333-3333-3333-333333333333"}
	store := marketingReadinessMemory{adminMemory: m, prices: map[string]TierPriceSnapshot{}}
	s := &Service{locales: []string{"zh-CN"}}
	missing, err := s.readiness(context.Background(), store, "marketing_video", v)
	if err != nil || len(missing) == 0 {
		t.Fatal("missing configured tier did not block publication", missing, err)
	}
	for _, r := range MarketingPlanTiers(*v.MarketingPlan) {
		store.prices[r.TierID] = facts.TierPriceSnapshot{TierID: r.TierID, CapabilityCode: "other.capability", Unit: "request"}
	}
	missing, err = s.readiness(context.Background(), store, "marketing_video", v)
	if err != nil || len(missing) == 0 {
		t.Fatal("foreign capability tier published", missing, err)
	}
	for id, code := range map[string]string{v.MarketingPlan.ScriptTierID: "script.generate", v.MarketingPlan.KeyframeTierID: "image.generate", v.MarketingPlan.VideoTierID: "video.image_to_video"} {
		p := store.prices[id]
		p.CapabilityCode = code
		store.prices[id] = p
	}
	executionPricesForTest(store.prices)
	missing, err = s.readiness(context.Background(), store, "marketing_video", v)
	if err != nil || len(missing) != 0 {
		t.Fatal("valid plan rejected", missing, err)
	}
	p := store.prices[v.MarketingPlan.ScriptTierID]
	p.Unit = "second"
	store.prices[p.TierID] = p
	missing, err = s.readiness(context.Background(), store, "marketing_video", v)
	if err != nil || len(missing) == 0 {
		t.Fatal("incompatible metering published", missing, err)
	}
	v.MarketingPlan.KeyframeTierID = v.MarketingPlan.ScriptTierID
	v.MarketingPlan.VideoTierID = v.MarketingPlan.ScriptTierID
	missing, err = s.readiness(context.Background(), store, "marketing_video", v)
	if err != nil || len(missing) == 0 {
		t.Fatal("shared tier hid incompatible metering", missing, err)
	}
}

func TestMarketingPlanMeteringUsesConfiguredCeilingsAndRejectsIncompatibleUnits(t *testing.T) {
	voice := "44444444-4444-4444-4444-444444444444"
	p := MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, MaxVoiceCharacters: 120, ScriptTierID: "11111111-1111-1111-1111-111111111111", KeyframeTierID: "22222222-2222-2222-2222-222222222222", VideoTierID: "33333333-3333-3333-3333-333333333333", VoiceTierID: &voice}
	prices := map[string]TierPriceSnapshot{
		p.ScriptTierID:   {TierID: p.ScriptTierID, Unit: "request", CapabilityCode: "script.generate"},
		p.KeyframeTierID: {TierID: p.KeyframeTierID, Unit: "image", CapabilityCode: "image.generate"},
		p.VideoTierID:    {TierID: p.VideoTierID, Unit: "second", CapabilityCode: "video.image_to_video"},
		voice:            {TierID: voice, Unit: "character", CapabilityCode: "speech.synthesize"},
	}
	executionPricesForTest(prices)
	lines, err := MarketingPlanLines(p, prices)
	if err != nil || len(lines) != 4 {
		t.Fatal(lines, err)
	}
	for i, want := range []string{"1", "4", "6", "120"} {
		if lines[i].MaxQuantity != want {
			t.Fatalf("line %d quantity=%s want=%s", i, lines[i].MaxQuantity, want)
		}
	}
	for _, unit := range []string{"shot", "request", "call", "unit"} {
		video := prices[p.VideoTierID]
		video.Unit = unit
		prices[p.VideoTierID] = video
		counted, e := MarketingPlanLines(p, prices)
		if e != nil || counted[2].MaxQuantity != "2" {
			t.Fatalf("video %s did not preserve planned shot count: %+v %v", unit, counted, e)
		}
	}
	video := prices[p.VideoTierID]
	video.Unit = "second"
	prices[p.VideoTierID] = video
	bad := prices[p.ScriptTierID]
	bad.Unit = "second"
	prices[p.ScriptTierID] = bad
	if _, err = MarketingPlanLines(p, prices); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("script seconds accepted", err)
	}
	bad.Unit = "request"
	bad.Spec = json.RawMessage(`{"resolution":"1080p"}`)
	prices[p.ScriptTierID] = bad
	if _, err = MarketingPlanLines(p, prices); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("silent resolution change", err)
	}
	delete(prices, p.KeyframeTierID)
	if _, err = MarketingPlanLines(p, prices); err == nil {
		t.Fatal("missing configured tier was omitted")
	}
}

// A request-metered tier is not interchangeable across creative stages.
func TestMarketingPlanRejectsWrongStageCapabilityWithCompatibleMetering(t *testing.T) {
	voice := "44444444-4444-4444-4444-444444444444"
	p := MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, MaxVoiceCharacters: 120, ScriptTierID: "11111111-1111-1111-1111-111111111111", KeyframeTierID: "22222222-2222-2222-2222-222222222222", VideoTierID: "33333333-3333-3333-3333-333333333333", VoiceTierID: &voice}
	prices := map[string]TierPriceSnapshot{
		p.ScriptTierID:   {TierID: p.ScriptTierID, CapabilityCode: "script.generate", Unit: "request"},
		p.KeyframeTierID: {TierID: p.KeyframeTierID, CapabilityCode: "image.generate", Unit: "request"},
		p.VideoTierID:    {TierID: p.VideoTierID, CapabilityCode: "video.image_to_video", Unit: "request"},
		voice:            {TierID: voice, CapabilityCode: "speech.synthesize", Unit: "request"},
	}
	executionPricesForTest(prices)
	if _, err := MarketingPlanLines(p, prices); err != nil {
		t.Fatal("valid stage assignments rejected", err)
	}
	for _, tc := range []struct{ stage, id, wrong string }{{"script", p.ScriptTierID, "video.image_to_video"}, {"keyframe", p.KeyframeTierID, "script.generate"}, {"video", p.VideoTierID, "image.generate"}, {"voice", voice, "video.image_to_video"}} {
		t.Run(tc.stage, func(t *testing.T) {
			original := prices[tc.id]
			bad := original
			bad.CapabilityCode = tc.wrong
			prices[tc.id] = bad
			defer func() { prices[tc.id] = original }()
			if _, err := MarketingPlanLines(p, prices); !errors.Is(err, identity.ErrInvalid) {
				t.Fatal("wrong stage capability with valid unit admitted", err)
			}
		})
	}
}

func executionPricesForTest(prices map[string]TierPriceSnapshot) {
	for id, p := range prices {
		mode := map[string]string{"script.generate": "text_json", "image.generate": "text_image", "video.image_to_video": "first_frame_video"}[p.CapabilityCode]
		if mode == "" {
			continue
		}
		c := executionFixture(mode)
		if mode == "first_frame_video" {
			c.Seconds = NumberConstraint{State: "range", Min: 2, Max: 15}
		}
		p.CapabilitySpec = executionSpec(c)
		if len(p.Spec) == 0 {
			p.Spec = json.RawMessage(`{}`)
		}
		if mode == "text_image" {
			p.Spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		prices[id] = p
	}
}
