package billing

import (
	"regexp"

	"dianying.local/backend/internal/kernel"
)

// MarketingBatchPlan freezes the billing scopes for the first batch workflow.
// Shared lines belong to the parent task and are consumed once. Variant lines
// remain keyed by variant so each child can execute, settle, and recover on its
// own without copying a shared charge into every child.
type MarketingBatchPlan struct {
	Shared   []QuoteLineSpec
	Variants map[string][]QuoteLineSpec
}

var marketingVariantKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func PlanMarketingBatch(shared []QuoteLineSpec, variants map[string][]QuoteLineSpec) (MarketingBatchPlan, error) {
	if len(shared) == 0 || len(variants) == 0 || len(variants) > 1000 {
		return MarketingBatchPlan{}, kernel.ErrInvalid
	}
	sharedOut := append([]QuoteLineSpec(nil), shared...)
	seen := make(map[string]struct{}, len(shared))
	for _, line := range sharedOut {
		if !quoteKey.MatchString(line.Key) {
			return MarketingBatchPlan{}, kernel.ErrInvalid
		}
		if _, found := seen[line.Key]; found {
			return MarketingBatchPlan{}, kernel.ErrInvalid
		}
		seen[line.Key] = struct{}{}
	}
	variantOut := make(map[string][]QuoteLineSpec, len(variants))
	for key, lines := range variants {
		if !marketingVariantKey.MatchString(key) || len(lines) == 0 || len(lines) > 10000 {
			return MarketingBatchPlan{}, kernel.ErrInvalid
		}
		lineOut := append([]QuoteLineSpec(nil), lines...)
		lineKeys := make(map[string]struct{}, len(lineOut))
		for _, line := range lineOut {
			if !quoteKey.MatchString(line.Key) {
				return MarketingBatchPlan{}, kernel.ErrInvalid
			}
			if _, sharedLine := seen[line.Key]; sharedLine {
				return MarketingBatchPlan{}, kernel.ErrConflict
			}
			if _, found := lineKeys[line.Key]; found {
				return MarketingBatchPlan{}, kernel.ErrInvalid
			}
			lineKeys[line.Key] = struct{}{}
		}
		variantOut[key] = lineOut
	}
	return MarketingBatchPlan{Shared: sharedOut, Variants: variantOut}, nil
}
