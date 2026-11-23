package billing

import (
	"encoding/json"
	"errors"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestIncludedRegenerationUsesBothFrozenStoryboardAllowances(t *testing.T) {
	budget := MarketingBudget{ParameterSnapshot: json.RawMessage(`{"marketing_regeneration":{"version":"7","value":{"script":4,"storyboard":2,"storyboardImage":1e0,"voicePreview":1,"shotVideo":0}},"retry_multiplier":{"version":"1","value":1.3}}`)}
	if err := budget.RequireIncludedRegeneration(RegenerateScriptAndStoryboard, 1); err != nil {
		t.Fatalf("second joint regeneration should be included: %v", err)
	}
	if err := budget.RequireIncludedRegeneration(RegenerateScriptAndStoryboard, 2); !errors.Is(err, ErrAdditionalQuoteRequired) {
		t.Fatalf("joint regeneration exceeded the smaller frozen allowance: %v", err)
	}
	if err := budget.RequireIncludedRegeneration(RegenerateKeyframe, 0); err != nil {
		t.Fatalf("first keyframe regeneration should be included: %v", err)
	}
	if err := budget.RequireIncludedRegeneration(RegenerateKeyframe, 1); !errors.Is(err, ErrAdditionalQuoteRequired) {
		t.Fatalf("keyframe regeneration exceeded its frozen allowance: %v", err)
	}
}

func TestIncludedRegenerationRejectsIncompleteOrInvalidSnapshot(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"marketing_regeneration":{"version":"7","value":{"script":4}}}`,
		`{"marketing_regeneration":{"version":"7","value":{"script":1.5,"storyboard":2}}}`,
		`{"marketing_regeneration":{"version":"7","value":{"script":-1,"storyboard":2}}}`,
	} {
		budget := MarketingBudget{ParameterSnapshot: json.RawMessage(raw)}
		if err := budget.RequireIncludedRegeneration(RegenerateScriptAndStoryboard, 0); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("inapplicable snapshot authorized regeneration: %v", err)
		}
	}
}

func TestRegenerationIncrementQuotesOneOutputAtTheFrozenRate(t *testing.T) {
	draft := QuoteLineSpec{
		Key: "script", CapabilityCode: "script.generate", Unit: "request", CreditsPerUnit: "11",
		Quantity: "1", MaxQuantity: "1", CapabilitySpec: json.RawMessage(`{}`), TierSpec: json.RawMessage(`{}`),
		CapabilityVersionID: kernel.NewID(), TierID: kernel.NewID(), TierVersionID: kernel.NewID(), PriceVersionID: kernel.NewID(),
	}
	image := draft
	image.Key, image.CapabilityCode, image.Unit = "frame", "image.generate", "image"
	image.CreditsPerUnit, image.Quantity, image.MaxQuantity = "7", "4", "4"
	image.PriceVersionID = kernel.NewID()
	budget := MarketingBudget{
		ParameterSnapshot: json.RawMessage(`{"marketing_regeneration":{"version":"7","value":{"script":4,"storyboard":2,"storyboardImage":1}}}`),
		Lines:             []QuoteLineSnapshot{{QuoteLineSpec: draft}, {QuoteLineSpec: image}},
	}
	for _, tc := range []struct {
		kind, key, price, priceVersion string
		used                           int64
	}{
		{RegenerateScriptAndStoryboard, "preview_regeneration_script_and_storyboard", "11", draft.PriceVersionID, 2},
		{RegenerateKeyframe, "preview_regeneration_keyframe", "7", image.PriceVersionID, 1},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			line, err := budget.RegenerationIncrementLine(tc.kind, tc.used, false)
			if err != nil {
				t.Fatal(err)
			}
			if line.Key != tc.key || line.MaxCredits != tc.price || line.EstimateCredits != tc.price || line.PriceVersionID != tc.priceVersion ||
				line.Quantity != "1" || line.MaxQuantity != "1" || line.CoveredCredits != "" {
				t.Fatalf("unexpected increment: %+v", line)
			}
		})
	}
	if _, err := budget.RegenerationIncrementLine(RegenerateScriptAndStoryboard, 1, false); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("new quote used despite a frozen included allowance: %v", err)
	}
	released, err := budget.RegenerationIncrementLine(RegenerateKeyframe, 0, true)
	if err != nil || released.Key != "preview_regeneration_keyframe" || released.MaxCredits != "7" || released.PriceVersionID != image.PriceVersionID {
		t.Fatalf("released original funding should reprice one frame despite remaining allowance: %+v, %v", released, err)
	}
}
