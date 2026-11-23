package creation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"dianying.local/backend/internal/kernel"
)

const ShotCompilerV1 = "shot-compiler-v1"

var ErrShotRuleUnavailable = errors.New("shot compilation rule unavailable")

// Limits are the caller's frozen workflow authority, not a model support table.
// Catalog/protocol constraints and authorized media binding remain separate.
type ShotCompileLimits struct {
	NativeSeconds                                     []int  `json:",omitempty"`
	NativeConstraintDigest                            string `json:",omitempty"`
	MaxShots, MaxKeyframes                            int
	DurationMs, AspectRatio, Resolution               string
	VisualPromptBytes, MotionPromptBytes, SourceBytes int
}
type ShotCompileInput struct {
	ProductionProfile             *ProductionProfileSource
	RuleVersion, ConstraintDigest string
	Content                       StoryboardContent
	Limits                        ShotCompileLimits
}
type CompiledShot struct {
	ProductionProfile                  *ProductionProfileCompilation `json:",omitempty"`
	Source                             StoryboardShot
	VisualPrompt, MotionPrompt, Digest string
}
type CompiledStoryboard struct {
	ProductionProfile                                   *ProductionProfileCompilation `json:",omitempty"`
	RuleVersion, SourceDigest, ConstraintDigest, Digest string
	Shots                                               []CompiledShot
}

func (s CompiledStoryboard) Shot(id string) (CompiledShot, error) {
	for _, shot := range s.Shots {
		if shot.Source.ID == id {
			return shot, nil
		}
	}
	return CompiledShot{}, kernel.ErrNotFound
}
func ShotRuleAvailable(version string) bool {
	return version == ShotCompilerV1 || version == ProductionProfileCompilerV1 || version == NativeVideoRuleV1
}
func shotDigest(value any) string {
	raw, _ := json.Marshal(value)
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}

// CompileShots derives an in-memory view only. It never repairs or mutates a
// candidate, changes its timeline, resolves a media reference, or performs I/O.
func CompileShots(in ShotCompileInput) (CompiledStoryboard, error) {
	var out CompiledStoryboard
	// These registered rules predate independent caption/audio timelines.
	// Only the separately registered timeline compiler may consume schema 2.
	if in.Content.SchemaVersion != 1 && !(in.Content.SchemaVersion == 2 && in.RuleVersion == NativeVideoRuleV1) {
		return out, ErrShotRuleUnavailable
	}
	if in.RuleVersion == NativeVideoRuleV1 && in.Content.SchemaVersion != 2 {
		return out, ErrShotRuleUnavailable
	}
	if !ShotRuleAvailable(in.RuleVersion) {
		return out, ErrShotRuleUnavailable
	}
	profile, e := CompileProductionProfile(in.RuleVersion, in.ProductionProfile)
	if e != nil {
		return out, e
	}
	digest, e := ValidateStoryboardContent(in.Content)
	if e != nil {
		return out, e
	}
	l := in.Limits
	c := in.Content
	if in.RuleVersion == NativeVideoRuleV1 {
		if in.ProductionProfile == nil || c.ProductionProfile == nil || c.ProductionProfile.SkillVersionID != in.ProductionProfile.SkillVersionID || c.ProductionProfile.ProfileKey != in.ProductionProfile.Profile.Key || c.ProductionProfile.Digest != in.ProductionProfile.Digest || c.NativeVideoPlan == nil {
			return out, kernel.ErrConflict
		}
		plan, err := PlanNativeVideo(c, l.NativeSeconds, l.NativeConstraintDigest)
		if err != nil || !reflect.DeepEqual(plan, *c.NativeVideoPlan) {
			return out, kernel.ErrConflict
		}
	}
	if len(in.ConstraintDigest) != 64 || strings.Trim(in.ConstraintDigest, "0123456789abcdef") != "" || l.MaxShots < 1 || l.MaxShots > 200 || l.MaxKeyframes < 1 || l.MaxKeyframes > 600 || len(c.Shots) > l.MaxShots || len(c.Shots) > l.MaxKeyframes || c.DurationMs != l.DurationMs || c.AspectRatio != l.AspectRatio || c.Resolution != l.Resolution || l.SourceBytes < 1 || l.SourceBytes > 65536 || l.VisualPromptBytes < 1 || l.MotionPromptBytes < 1 || l.VisualPromptBytes > 65536 || l.MotionPromptBytes > 65536 {
		return out, kernel.ErrInvalid
	}
	// Own every reference in the view, including pointer/slice fields, so callers
	// cannot accidentally edit an original confirmed document through the result.
	raw, _ := json.Marshal(c)
	var frozen StoryboardContent
	if e = json.Unmarshal(raw, &frozen); e != nil {
		return out, e
	}
	out = CompiledStoryboard{ProductionProfile: profile, RuleVersion: in.RuleVersion, SourceDigest: digest, ConstraintDigest: in.ConstraintDigest, Shots: []CompiledShot{}}
	for _, source := range frozen.Shots {
		if len(frozen.Script)+len(source.Title)+len(source.Dialogue) > l.SourceBytes {
			return CompiledStoryboard{}, kernel.ErrInvalid
		}
		if source.Dialogue != "" && source.Dialogue == frozen.Script {
			return CompiledStoryboard{}, kernel.ErrInvalid
		}
		visual, motion := shotPromptsV1(frozen, source)
		if len(visual) > l.VisualPromptBytes || len(motion) > l.MotionPromptBytes {
			return CompiledStoryboard{}, kernel.ErrInvalid
		}
		shot := CompiledShot{Source: source, VisualPrompt: visual, MotionPrompt: motion}
		if profile != nil {
			copy := *profile
			shot.ProductionProfile = &copy
		}
		shot.Digest = shotDigest(struct {
			Rule, Document, Constraint string
			Limits                     ShotCompileLimits
			Shot                       CompiledShot
		}{in.RuleVersion, digest, in.ConstraintDigest, l, shot})
		out.Shots = append(out.Shots, shot)
	}
	out.Digest = shotDigest(struct {
		Rule, Document, Constraint string
		Limits                     ShotCompileLimits
		Shots                      []CompiledShot
	}{in.RuleVersion, digest, in.ConstraintDigest, l, out.Shots})
	return out, nil
}
