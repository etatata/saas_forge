package billing

import (
	"math/big"
	"strconv"

	"dianying.local/backend/internal/kernel"
)

// NativeCostUsage is a verified numeric input. Provider decoding and evidence
// ownership stay in ai; this policy never promotes an estimate to actual cost.
type NativeCostUsage struct{ InputTokens, OutputTokens, ImageCount, VideoSeconds, VideoCount int64 }
type NativeCostEstimate struct{ Currency, Unit, Estimate, Quantity, PriceRef, PolicyRef, SourceRef string }

// EstimateM1NativeCost preserves the approved, closed M1 rate policy. Adding a
// provider/rate requires an explicit successor policy, not a runtime override.
func EstimateM1NativeCost(capability string, heldMicros int64, usage *NativeCostUsage) (NativeCostEstimate, error) {
	out := NativeCostEstimate{Currency: "CNY", PriceRef: "m1-approved-model-rate-2026-11-14", PolicyRef: "m1-native-cost-estimate-v1", SourceRef: "m1-native-observation-v1"}
	switch capability {
	case "script.generate":
		out.Unit = "request"
	case "image.generate":
		out.Unit = "image"
	case "video.image_to_video":
		out.Unit = "second"
	default:
		return NativeCostEstimate{}, kernel.ErrInvalid
	}
	if heldMicros < 0 || usage != nil && heldMicros != 0 || usage == nil && heldMicros == 0 {
		return NativeCostEstimate{}, kernel.ErrInvalid
	}
	amount := new(big.Rat).SetFrac64(heldMicros, 1000000)
	if usage != nil {
		u := *usage
		valid := false
		switch capability {
		case "script.generate":
			valid = u.InputTokens > 0 && u.OutputTokens > 0 && u.ImageCount == 0 && u.VideoSeconds == 0 && u.VideoCount == 0
			if valid {
				amount.Add(new(big.Rat).Mul(new(big.Rat).SetInt64(u.InputTokens), big.NewRat(8, 10000000)), new(big.Rat).Mul(new(big.Rat).SetInt64(u.OutputTokens), big.NewRat(2, 1000000)))
			}
		case "image.generate":
			valid = u.ImageCount > 0 && u.InputTokens == 0 && u.OutputTokens == 0 && u.VideoSeconds == 0 && u.VideoCount == 0
			if valid {
				amount.Mul(new(big.Rat).SetInt64(u.ImageCount), big.NewRat(1, 5))
			}
		case "video.image_to_video":
			valid = u.VideoCount > 0 && u.VideoSeconds > 0 && u.ImageCount == 0 && u.InputTokens == 0 && u.OutputTokens == 0
			if valid {
				amount.Mul(new(big.Rat).SetInt64(u.VideoSeconds), big.NewRat(3, 5))
			}
		}
		if !valid {
			return NativeCostEstimate{}, kernel.ErrInvalid
		}
		out.Quantity = "1"
		if capability == "image.generate" {
			out.Quantity = strconv.FormatInt(u.ImageCount, 10)
		}
		if capability == "video.image_to_video" {
			out.Quantity = strconv.FormatInt(u.VideoSeconds, 10)
		}
	}
	out.Estimate = amount.FloatString(9)
	return out, nil
}
