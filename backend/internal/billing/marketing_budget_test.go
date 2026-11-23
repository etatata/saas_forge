package billing

import (
	"encoding/json"
	"testing"
)

func budgetLine(key, quantity string) QuoteLineSpec {
	return QuoteLineSpec{Key: key, CapabilityCode: "video.image_to_video", CapabilityVersionID: "11111111-1111-1111-1111-111111111111", CapabilitySpec: json.RawMessage(`{}`), TierID: "22222222-2222-2222-2222-222222222222", TierVersionID: "33333333-3333-3333-3333-333333333333", TierSpec: json.RawMessage(`{}`), PriceVersionID: "44444444-4444-4444-4444-444444444444", Unit: "second", CreditsPerUnit: "10", Quantity: quantity, MaxQuantity: quantity, Scope: json.RawMessage(`{"stage":"shots"}`)}
}
func TestMarketingBudgetQuotesOnlyAdditionalQuantity(t *testing.T) {
	old, err := CalculateQuote([]QuoteLineSpec{budgetLine("shots", "1.1")})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanMarketingCoverage(old.Lines, []QuoteLineSpec{budgetLine("shots", "1.1")})
	if err != nil || len(plan.Additional) != 0 || plan.AdditionalCredits != 0 {
		t.Fatal("covered stage charged again", plan, err)
	}
	plan, err = PlanMarketingCoverage(old.Lines, []QuoteLineSpec{budgetLine("shots", "1.6")})
	if err != nil || len(plan.Additional) != 1 || plan.AdditionalCredits != 5 || plan.Additional[0].Quantity != "1.6" || plan.Additional[0].CoveredCredits != "11" {
		t.Fatal("must charge delta five, not total sixteen", plan, err)
	}
	// Today's price is irrelevant to quantities covered by the frozen budget.
	repriced := budgetLine("shots", "1.6")
	repriced.CreditsPerUnit = "20"
	repriced.PriceVersionID = "55555555-5555-5555-5555-555555555555"
	plan, err = PlanMarketingCoverage(old.Lines, []QuoteLineSpec{repriced})
	if err != nil || plan.AdditionalCredits != 5 {
		t.Fatal("publication repriced old budget", plan, err)
	}
}
func TestMarketingBudgetCoverageRetainsPerUnitRounding(t *testing.T) {
	old, _ := CalculateQuote([]QuoteLineSpec{budgetLine("shots", "0.11")})                      // 2 Credits already covered.
	plan, err := PlanMarketingCoverage(old.Lines, []QuoteLineSpec{budgetLine("shots", "0.21")}) // 3 total, delta 1.
	if err != nil || plan.AdditionalCredits != 1 {
		t.Fatal("independent delta rounding overcharged", plan, err)
	}
}
