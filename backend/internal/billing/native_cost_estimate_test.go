package billing

import "testing"

func TestM1NativeCostEstimatePreservesApprovedEvidencePolicy(t *testing.T) {
	for _, tc := range []struct {
		capability           string
		hold                 int64
		usage                *NativeCostUsage
		want, unit, quantity string
	}{
		{"script.generate", 200000, nil, "0.200000000", "request", ""},
		{"script.generate", 0, &NativeCostUsage{InputTokens: 1000, OutputTokens: 500}, "0.001800000", "request", "1"},
		{"image.generate", 0, &NativeCostUsage{ImageCount: 1}, "0.200000000", "image", "1"},
		{"video.image_to_video", 0, &NativeCostUsage{VideoSeconds: 6, VideoCount: 1}, "3.600000000", "second", "6"},
	} {
		got, err := EstimateM1NativeCost(tc.capability, tc.hold, tc.usage)
		if err != nil || got.Estimate != tc.want || got.Unit != tc.unit || got.Quantity != tc.quantity || got.Currency != "CNY" || got.PriceRef != "m1-approved-model-rate-2026-11-14" || got.PolicyRef != "m1-native-cost-estimate-v1" || got.SourceRef != "m1-native-observation-v1" {
			t.Fatalf("%s: %+v %v", tc.capability, got, err)
		}
	}
	for _, tc := range []struct {
		capability string
		hold       int64
		usage      *NativeCostUsage
	}{{"other", 1, nil}, {"image.generate", -1, nil}, {"image.generate", 0, &NativeCostUsage{ImageCount: -1}}, {"video.image_to_video", 0, &NativeCostUsage{VideoSeconds: -1, VideoCount: 1}}, {"script.generate", 1, &NativeCostUsage{InputTokens: 1, OutputTokens: 1}}} {
		if _, err := EstimateM1NativeCost(tc.capability, tc.hold, tc.usage); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestM1NativeCostArithmeticDoesNotDuplicateProviderLimits(t *testing.T) {
	for _, tc := range []struct {
		capability       string
		usage            NativeCostUsage
		amount, quantity string
	}{
		{"script.generate", NativeCostUsage{InputTokens: 160000, OutputTokens: 20000}, "0.168000000", "1"},
		{"image.generate", NativeCostUsage{ImageCount: 2}, "0.400000000", "2"},
		{"video.image_to_video", NativeCostUsage{VideoSeconds: 9223372036854775807, VideoCount: 1}, "5534023222112865484.200000000", "9223372036854775807"},
	} {
		got, err := EstimateM1NativeCost(tc.capability, 0, &tc.usage)
		if err != nil || got.Estimate != tc.amount || got.Quantity != tc.quantity {
			t.Fatal(got, err)
		}
	}
}
