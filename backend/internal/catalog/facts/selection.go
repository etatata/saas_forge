package facts

import (
	"context"
	"encoding/json"
)

type TierPriceSnapshot struct {
	CapabilityVersionID string
	CapabilitySpec      json.RawMessage
	CapabilityCode      string
	TierID              string
	TierVersionID       string
	PriceVersionID      string
	CreditsPerUnit      string
	Unit                string
	Spec                json.RawMessage
}

type DraftSkill struct {
	SamplePolicy       string              `json:"samplePolicy,omitempty"`
	PreferenceSupport  *PreferenceSupport  `json:"preferenceSupport,omitempty"`
	ProductionProfiles []ProductionProfile `json:"productionProfiles,omitempty"`
	SkillID            string              `json:"-"`
	Code               string              `json:"code"`
	Name               string              `json:"name"`
	VersionID          *string             `json:"versionId"`
	Workflow           string              `json:"workflow"`
	Defaulted          bool                `json:"defaulted"`
	Available          bool                `json:"available"`
}

type SkillVersion struct {
	SkillID, VersionID, Code, Name, Workflow string
	ProductionProfiles                       []ProductionProfile `json:"productionProfiles,omitempty"`
}
type SkillReader interface {
	ReadCurrentPublishedSkill(context.Context, string) (SkillVersion, bool, error)
	ReadPublishedSkillVersion(context.Context, string) (SkillVersion, bool, error)
	ListPublishedSkills(context.Context) ([]SkillVersion, error)
}
type TierPriceReader interface {
	LockPublishedTier(context.Context, string) error
	ReadPublishedTier(context.Context, string) (TierPriceSnapshot, error)
}

type MarketingPlanRecord struct {
	Plan         *MarketingPlan
	Capabilities []string
}
