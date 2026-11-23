package catalog

import (
	"dianying.local/backend/internal/billing/metering"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"strconv"
	"strings"
)

type MarketingPlan = facts.MarketingPlan

const (
	SampleFirstV1               = "sample-first-v1"
	SampleFirstV1WindowMS int64 = 20000
)

func ValidateMarketingPlan(p MarketingPlan) error {
	if p.SamplePolicy != "" && p.SamplePolicy != SampleFirstV1 {
		return identity.ErrInvalid
	}
	duration, err := strconv.ParseInt(p.DurationMs, 10, 64)
	if err != nil || duration < 1 || duration > 600000 || strconv.FormatInt(duration, 10) != p.DurationMs || p.MaxShots < 1 || p.MaxShots > 200 || p.MaxKeyframes < 1 || p.MaxKeyframes > 600 || p.MaxVoiceCharacters < 0 || p.MaxVoiceCharacters > 800000 {
		return identity.ErrInvalid
	}
	if p.AspectRatio != "9:16" && p.AspectRatio != "16:9" && p.AspectRatio != "1:1" {
		return identity.ErrInvalid
	}
	if p.Resolution != "720p" && p.Resolution != "1080p" {
		return identity.ErrInvalid
	}
	for _, id := range []string{p.ScriptTierID, p.KeyframeTierID, p.VideoTierID} {
		if !validUUID(id) {
			return identity.ErrInvalid
		}
	}
	if (p.MaxVoiceCharacters > 0) != (p.VoiceTierID != nil) {
		return identity.ErrInvalid
	}
	if p.VoiceTierID != nil && !validUUID(*p.VoiceTierID) {
		return identity.ErrInvalid
	}
	return nil
}

type MarketingPlanLine struct {
	Stage       string
	Price       TierPriceSnapshot
	MaxQuantity string
}
type MarketingPlanTier struct{ Stage, TierID, CapabilityCode string }

func MarketingPlanTiers(p MarketingPlan) []MarketingPlanTier {
	out := []MarketingPlanTier{{"script", p.ScriptTierID, "script.generate"}, {"keyframe", p.KeyframeTierID, "image.generate"}, {"video", p.VideoTierID, "video.image_to_video"}}
	if p.VoiceTierID != nil {
		out = append(out, MarketingPlanTier{"voice", *p.VoiceTierID, "speech.synthesize"})
	}
	return out
}

// MarketingPlanLines translates operator ceilings to published metering units;
// Credits arithmetic and quote persistence remain billing responsibilities.
func MarketingPlanLines(p MarketingPlan, prices map[string]TierPriceSnapshot) ([]MarketingPlanLine, error) {
	if err := ValidateMarketingPlan(p); err != nil {
		return nil, err
	}
	ms, _ := strconv.ParseInt(p.DurationMs, 10, 64)
	out := []MarketingPlanLine{}
	for _, ref := range MarketingPlanTiers(p) {
		price, ok := prices[ref.TierID]
		if !ok || price.TierID != ref.TierID {
			return nil, identity.ErrNotFound
		}
		if price.CapabilityCode != ref.CapabilityCode {
			return nil, identity.ErrInvalid
		}
		if ref.Stage != "voice" {
			constraints, e := InterpretExecutionConstraints(price.CapabilitySpec, price.Spec)
			if e != nil {
				return nil, e
			}
			if e = ValidateExecutionPlan(p, ref.Stage, constraints.Constraints, price.Spec); e != nil {
				return nil, e
			}
		}
		if len(price.Spec) > 0 {
			var spec map[string]json.RawMessage
			if json.Unmarshal(price.Spec, &spec) != nil {
				return nil, identity.ErrInvalid
			}
			for key, want := range map[string]string{"resolution": p.Resolution, "aspectRatio": p.AspectRatio} {
				if raw := spec[key]; len(raw) > 0 {
					var value string
					if json.Unmarshal(raw, &value) != nil || !strings.EqualFold(value, want) {
						return nil, identity.ErrInvalid
					}
				}
			}
		}
		outputs := int64(p.MaxShots)
		switch ref.Stage {
		case "script":
			outputs = 1
		case "keyframe":
			outputs = int64(p.MaxKeyframes)
		}
		quantity, err := metering.Quantity(price.CapabilityCode, price.Unit, metering.Facts{Outputs: outputs, DurationMS: ms, Characters: int64(p.MaxVoiceCharacters)})
		if err != nil || quantity == "0" {
			return nil, identity.ErrInvalid
		}
		out = append(out, MarketingPlanLine{Stage: ref.Stage, Price: price, MaxQuantity: quantity})
	}
	return out, nil
}
