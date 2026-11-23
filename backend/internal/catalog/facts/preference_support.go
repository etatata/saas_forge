package facts

import "context"

type PreferenceCombination struct {
	AspectRatio string `json:"aspectRatio"`
	Duration    string `json:"duration"`
	Resolution  string `json:"resolution"`
}

type PreferenceSourceVersion struct {
	CapabilityVersionID string `json:"capabilityVersionId"`
	TierVersionID       string `json:"tierVersionId"`
	ConstraintDigest    string `json:"constraintDigest"`
}

type PreferenceSupport struct {
	Status         string                    `json:"status"`
	SkillVersionID string                    `json:"skillVersionId"`
	Digest         string                    `json:"digest,omitempty"`
	Combinations   []PreferenceCombination   `json:"combinations"`
	Recommended    *PreferenceCombination    `json:"recommended,omitempty"`
	Sources        []PreferenceSourceVersion `json:"sources"`
}

type PreferenceSupportReader interface {
	TierPriceReader
	ReadMarketingPlanVersion(context.Context, string) (MarketingPlanRecord, error)
}
