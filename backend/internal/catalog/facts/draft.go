package facts

type SkillDisplay struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type SkillInput struct {
	Key      string            `json:"key"`
	Kind     string            `json:"kind"`
	Required bool              `json:"required"`
	Labels   map[string]string `json:"labels"`
}

type SkillConfirmation struct {
	Key    string            `json:"key"`
	Labels map[string]string `json:"labels"`
}

// SkillDraft is the editable content of one skill version. Drafts may be incomplete;
// completeness is only required for publication.
type SkillDraft struct {
	ProductionProfiles []ProductionProfile     `json:"productionProfiles,omitempty"`
	MarketingPlan      *MarketingPlan          `json:"marketingPlan,omitempty"`
	Workflow           *string                 `json:"workflow"`
	Capabilities       []string                `json:"capabilities"`
	Display            map[string]SkillDisplay `json:"display"`
	Inputs             []SkillInput            `json:"inputs"`
	Confirmations      []SkillConfirmation     `json:"confirmations"`
}

// MarketingPlan belongs to one immutable skill version. Prices remain in the
// published tier price book; this document supplies only output ceilings.
type MarketingPlan struct {
	SamplePolicy       string  `json:"samplePolicy,omitempty"`
	AspectRatio        string  `json:"aspectRatio"`
	Resolution         string  `json:"resolution"`
	DurationMs         string  `json:"durationMs"`
	MaxShots           int     `json:"maxShots"`
	MaxKeyframes       int     `json:"maxKeyframes"`
	MaxVoiceCharacters int     `json:"maxVoiceCharacters"`
	ScriptTierID       string  `json:"scriptTierId"`
	KeyframeTierID     string  `json:"keyframeTierId"`
	VideoTierID        string  `json:"videoTierId"`
	VoiceTierID        *string `json:"voiceTierId"`
}
