package creation

import (
	"regexp"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

// ProductionProfileCompilerV1 identifies the frozen profile-aware contract.
// Actual compiler interpretation is registered separately from input admission.
const ProductionProfileCompilerV1 = "marketing-profile-v1"

type ProductionProfileSource struct {
	SkillVersionID string                    `json:"skillVersionId"`
	Digest         string                    `json:"digest"`
	CompilerRule   string                    `json:"compilerRule"`
	Profile        catalog.ProductionProfile `json:"profile"`
}

// ProductionProfileCompilation is the typed whitelist carried by local views.
// Display names and private direction text never become diagnostic metadata.
type ProductionProfileCompilation struct {
	SkillVersionID, Key, Digest, CompilerRule        string
	Visual, Motion, Captions, Audio, Rhythm, Quality string
}

// CompileProductionProfile resolves only installed presets from a frozen source.
// It never consults the current catalog head or substitutes a default rule.
func CompileProductionProfile(rule string, source *ProductionProfileSource) (*ProductionProfileCompilation, error) {
	if rule == NativeVideoRuleV1 {
		// The new timeline rule consumes the original immutable profile; it
		// does not relabel the request's frozen profile compiler version.
		return CompileProductionProfile(ProductionProfileCompilerV1, source)
	}
	if rule == ShotCompilerV1 {
		if source != nil {
			return nil, ErrShotRuleUnavailable
		}
		return nil, nil
	}
	if rule != ProductionProfileCompilerV1 || source == nil || source.CompilerRule != rule || !projectID.MatchString(source.SkillVersionID) {
		return nil, ErrShotRuleUnavailable
	}
	digest, err := catalog.ProductionProfileDigest(source.Profile)
	if err != nil || digest != source.Digest {
		return nil, ErrUnavailable
	}
	p := source.Profile
	if p.Visual != "product-still-v1" || p.Motion != "slow-push-v1" || p.Captions != "noto-cjk-v1" || p.Audio != "uploaded-narration-v1" || p.Rhythm != "marketing-steady-v1" || p.Quality != "marketing-facts-v1" {
		return nil, ErrShotRuleUnavailable
	}
	return &ProductionProfileCompilation{SkillVersionID: source.SkillVersionID, Key: p.Key, Digest: digest, CompilerRule: rule, Visual: p.Visual, Motion: p.Motion, Captions: p.Captions, Audio: p.Audio, Rhythm: p.Rhythm, Quality: p.Quality}, nil
}

var productionProfileKey = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func selectedProductionProfile(input InputContent, skill catalog.DraftSkill) (*ProductionProfileSource, error) {
	if input.ProductionProfile != nil {
		return nil, identity.ErrInvalid
	}
	if len(skill.ProductionProfiles) == 0 && input.ProductionProfileKey == nil {
		return nil, nil // retain the original legacy path
	}
	if !skill.Available || skill.VersionID == nil || !projectID.MatchString(*skill.VersionID) ||
		(input.SkillVersionID != nil && *input.SkillVersionID != *skill.VersionID) {
		return nil, ErrUnavailable
	}
	if input.ProductionProfileKey != nil && (input.SkillVersionID == nil || !productionProfileKey.MatchString(*input.ProductionProfileKey)) {
		return nil, identity.ErrInvalid
	}
	for _, profile := range skill.ProductionProfiles {
		if input.ProductionProfileKey != nil && *input.ProductionProfileKey != profile.Key {
			continue
		}
		digest, err := catalog.ProductionProfileDigest(profile)
		if err != nil {
			return nil, err
		}
		return &ProductionProfileSource{SkillVersionID: *skill.VersionID, Digest: digest, CompilerRule: ProductionProfileCompilerV1, Profile: profile}, nil
	}
	return nil, ErrUnavailable
}

// ValidateFrozenProductionProfile checks the accepted source against the actual
// request identity. It never resolves a replacement from the current catalog.
func ValidateFrozenProductionProfile(input InputContent, skillVersion string) error {
	source := input.ProductionProfile
	if source == nil {
		if input.ProductionProfileKey != nil {
			return ErrUnavailable
		}
		return nil
	}
	if !projectID.MatchString(skillVersion) || source.SkillVersionID != skillVersion ||
		input.SkillVersionID == nil || *input.SkillVersionID != skillVersion ||
		input.ProductionProfileKey == nil || *input.ProductionProfileKey != source.Profile.Key ||
		source.CompilerRule != ProductionProfileCompilerV1 {
		return ErrUnavailable
	}
	digest, err := catalog.ProductionProfileDigest(source.Profile)
	if err != nil || digest != source.Digest {
		return ErrUnavailable
	}
	return nil
}
