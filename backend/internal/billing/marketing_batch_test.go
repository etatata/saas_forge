package billing

import (
	"testing"
)

func TestPlanMarketingBatchSharesScriptAndKeepsVariantLinesIndependent(t *testing.T) {
	shared := []QuoteLineSpec{{Key: "script", CapabilityCode: "text.generate", Unit: "call", Quantity: "1", MaxQuantity: "1"}}
	variants := map[string][]QuoteLineSpec{
		"first":  {{Key: "keyframes", CapabilityCode: "image.generate", Unit: "call", Quantity: "2", MaxQuantity: "2"}},
		"second": {{Key: "keyframes", CapabilityCode: "image.generate", Unit: "call", Quantity: "3", MaxQuantity: "3"}},
	}

	plan, err := PlanMarketingBatch(shared, variants)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Shared) != 1 || plan.Shared[0].Key != "script" || len(plan.Variants) != 2 {
		t.Fatalf("shared or variant plan lost: %#v", plan)
	}
	if len(plan.Variants["first"]) != 1 || plan.Variants["first"][0].Quantity != "2" || len(plan.Variants["second"]) != 1 || plan.Variants["second"][0].Quantity != "3" {
		t.Fatalf("variant lines were combined: %#v", plan.Variants)
	}
	if plan.Shared[0].Key == plan.Variants["first"][0].Key {
		t.Fatal("shared line was duplicated into a variant")
	}
}

func TestPlanMarketingBatchRejectsUnusableVariantKeysAndDuplicateSharedLines(t *testing.T) {
	line := QuoteLineSpec{Key: "script", CapabilityCode: "text.generate", Unit: "call", Quantity: "1", MaxQuantity: "1"}
	for name, variants := range map[string]map[string][]QuoteLineSpec{
		"empty key":   {"": {line}},
		"empty lines": {"first": nil},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := PlanMarketingBatch([]QuoteLineSpec{line}, variants); err == nil {
				t.Fatal("invalid batch plan accepted")
			}
		})
	}
	duplicate := []QuoteLineSpec{line, line}
	if _, err := PlanMarketingBatch(duplicate, map[string][]QuoteLineSpec{"first": {line}}); err == nil {
		t.Fatal("duplicate shared line accepted")
	}
	if _, err := PlanMarketingBatch([]QuoteLineSpec{line}, map[string][]QuoteLineSpec{"first": {line}}); err == nil {
		t.Fatal("shared line copied into variant accepted")
	}
}
