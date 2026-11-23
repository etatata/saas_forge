package catalog

import (
	"dianying.local/backend/internal/platformconfig"
	"errors"
	"testing"
)

func TestTierMarginUsesExactWorstCostAndPublishedPolicy(t *testing.T) {
	check, err := calculateTierMargin("1", "1.3", "0.30", "0.10", "20")
	if err != nil || !check.Passed || check.SuggestedCredits != "19" || check.MarginRatio != "0.350000000000" {
		t.Fatalf("margin: %#v %v", check, err)
	}
	// A higher model cost alters the margin, never the tier's Credits price.
	check, err = calculateTierMargin("2", "1.3", "0.30", "0.10", "20")
	if err != nil || check.Passed || check.CreditsPerUnit != "20" || check.SuggestedCredits != "38" {
		t.Fatalf("more expensive model: %#v %v", check, err)
	}
}
func TestTierMarginRejectsUnknownCostAndPreservesExactRounding(t *testing.T) {
	if _, err := calculateTierMargin("", "1.3", "0.30", "0.10", "20"); !errors.Is(err, ErrCostUnverified) {
		t.Fatalf("unknown cost treated as zero: %v", err)
	}
	check, err := calculateTierMargin("0.07", "1", "0.30", "0.10", "1")
	if err != nil || !check.Passed || check.SuggestedCredits != "1" {
		t.Fatalf("exact boundary: %#v %v", check, err)
	}
	for _, bad := range []string{"-1", "NaN", "1/2", "1e100", "0"} {
		if _, err := calculateTierMargin(bad, "1.3", "0.30", "0.10", "20"); err == nil {
			t.Errorf("invalid cost accepted: %s", bad)
		}
	}
}
func TestPackageNetCreditRevenueConvertsCurrencyAndFees(t *testing.T) {
	got, err := packageNetCreditPrice("USD", "1000", "1000", "7.2", "0.05")
	if err != nil || got != "0.068400000000" {
		t.Fatalf("USD net price: %s %v", got, err)
	}
	got, err = packageNetCreditPrice("CNY", "1000", "100", "1", "0.03")
	if err != nil || got != "0.097000000000" {
		t.Fatalf("CNY net price: %s %v", got, err)
	}
}

func TestFinancialPolicyValidationPreservesExactDecimalBoundary(t *testing.T) {
	if err := platformconfig.ValidateParameter("minimum_margin_ratio", []byte(`0.999999999999999999`)); err != nil {
		t.Fatalf("valid margin below1 rejected: %v", err)
	}
}

func TestMarginCheckStillReturnsFinanceDecisionWhenSuggestionExceedsStorage(t *testing.T) {
	c, err := calculateTierMargin("1", "1.3", "0.999999999999999999", "0.1", "20")
	if err != nil || c.Passed || c.SuggestedCredits != "13000000000000000000" {
		t.Fatalf("unrepresentable suggestion hid finance decision: %#v %v", c, err)
	}
}
