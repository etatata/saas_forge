package application

import (
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
)

// A six-second delivery consumes one shot/call but six seconds. Treating every
// frozen maximum as seconds incorrectly rejects each count-metered quote.
func TestM1ProductionPlanUsesFrozenMeteringUnit(t *testing.T) {
	content := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}, "CN")
	version := "00000000-0000-4000-8000-000000000001"
	content.Shots[0].KeyframeVersionID = &version
	digest, _ := creation.ValidateStoryboardContent(content)
	doc := creation.StoryboardDocument{Content: content, Digest: digest, Confirmed: true}
	for _, tc := range []struct {
		unit, maximum string
		allowed       bool
	}{
		{"second", "6", true}, {"shot", "1", true}, {"request", "1", true},
		{"call", "1", true}, {"unit", "1", true}, {"second", "5.9", false},
		{"image", "6", false}, {"", "6", false},
	} {
		t.Run(tc.unit, func(t *testing.T) {
			lines := []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: tc.unit, MaxQuantity: tc.maximum, CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}}
			plan, err := m1ProductionPlan(doc, lines)
			if (err == nil) != tc.allowed || tc.allowed && len(plan.Nodes) != 2 {
				t.Fatalf("unit=%q max=%s nodes=%d error=%v", tc.unit, tc.maximum, len(plan.Nodes), err)
			}
		})
	}
}

func TestStoryboardCoverageMetersOnlyNarratedSegments(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	for _, tc := range []struct{ unit, covered string }{{"character", "4"}, {"second", "2"}, {"request", "1"}, {"call", "1"}, {"unit", "1"}} {
		t.Run(tc.unit, func(t *testing.T) {
			calc, err := billing.CalculateQuote([]billing.QuoteLineSpec{{Key: "speech", CapabilityCode: "speech.synthesize", Unit: tc.unit, Quantity: tc.covered, MaxQuantity: tc.covered, CreditsPerUnit: "3", CapabilityVersionID: id, TierID: id, TierVersionID: id, PriceVersionID: id, CapabilitySpec: json.RawMessage(`{}`), TierSpec: json.RawMessage(`{}`)}})
			if err != nil {
				t.Fatal(err)
			}
			content := creation.StoryboardContent{DurationMs: "6000", Shots: []creation.StoryboardShot{{StartMs: "0", EndMs: "2000", Dialogue: "店映🙂A"}, {StartMs: "2000", EndMs: "4000"}, {StartMs: "4000", EndMs: "6000"}}}
			budget := billing.MarketingBudget{Lines: calc.Lines}
			coverage, err := storyboardCoverage(budget, content)
			if err != nil || coverage.AdditionalCredits != 0 || len(coverage.Combined) != 1 || coverage.Combined[0].MaxQuantity != tc.covered {
				t.Fatalf("narrated segment was overmetered: %+v %v", coverage, err)
			}
			content.Shots[0].Dialogue = ""
			coverage, err = storyboardCoverage(budget, content)
			if err != nil || coverage.AdditionalCredits != 0 || len(coverage.Additional) != 0 || len(coverage.Combined) != 1 || coverage.Combined[0].MaxQuantity != tc.covered {
				t.Fatalf("empty narration changed frozen coverage: %+v %v", coverage, err)
			}
		})
	}
}

func TestStoryboardCoverageEmptyNarrationRejectsInvalidFrozenUnit(t *testing.T) {
	content := creation.StoryboardContent{DurationMs: "6000", Shots: []creation.StoryboardShot{{StartMs: "0", EndMs: "6000"}}}
	for _, unit := range []string{"", "image", "other"} {
		budget := billing.MarketingBudget{Lines: []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{Key: "speech", CapabilityCode: "speech.synthesize", Unit: unit, Quantity: "1", MaxQuantity: "1", CreditsPerUnit: "3", CapabilityVersionID: "00000000-0000-4000-8000-000000000001", TierID: "00000000-0000-4000-8000-000000000001", TierVersionID: "00000000-0000-4000-8000-000000000001", PriceVersionID: "00000000-0000-4000-8000-000000000001", CapabilitySpec: json.RawMessage(`{}`), TierSpec: json.RawMessage(`{}`)}}}}
		if _, err := storyboardCoverage(budget, content); err == nil {
			t.Fatalf("invalid empty-speech unit %q accepted", unit)
		}
	}
}
