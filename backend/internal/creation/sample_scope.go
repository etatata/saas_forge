package creation

import (
	"fmt"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/kernel"
)

// ErrNoCompleteSampleShot means the window cannot contain the first complete shot.
var ErrNoCompleteSampleShot = fmt.Errorf("%w: no complete shot fits the sample window", kernel.ErrConflict)

func selectedSamplePolicy(in InputContent, skill catalog.DraftSkill) string {
	if skill.Available && !skill.Defaulted && skill.Workflow == "marketing_video" && skill.SamplePolicy == catalog.SampleFirstV1 &&
		in.SkillVersionID != nil && skill.VersionID != nil && *in.SkillVersionID == *skill.VersionID {
		return skill.SamplePolicy
	}
	return ""
}

func validateFrozenSamplePolicy(in InputContent, skillVersion, workflow string) error {
	if in.SamplePolicy != "" && (in.SamplePolicy != catalog.SampleFirstV1 || workflow != "marketing_video" ||
		in.SkillVersionID == nil || *in.SkillVersionID != skillVersion) {
		return kernel.ErrConflict
	}
	return nil
}

// StoryboardSampleScope indexes the original confirmed shot order. The first
// range covers [0, FirstEndMS) and the remaining range covers [FirstEndMS, DurationMS).
type StoryboardSampleScope struct {
	DurationMS     int64
	FirstEndMS     int64
	FirstShotCount int
}

func (s StoryboardSampleScope) RequiresContinuation() bool {
	return s.FirstEndMS < s.DurationMS
}

func PlanStoryboardSample(doc StoryboardDocument, windowMS int64) (StoryboardSampleScope, error) {
	if windowMS <= 0 {
		return StoryboardSampleScope{}, kernel.ErrInvalid
	}
	digest, err := ValidateStoryboardContent(doc.Content)
	if err != nil || !doc.Confirmed || doc.Digest != digest {
		return StoryboardSampleScope{}, kernel.ErrConflict
	}
	duration, _ := documentInteger(doc.Content.DurationMs)
	scope := StoryboardSampleScope{DurationMS: duration}
	for i, shot := range doc.Content.Shots {
		end, _ := documentInteger(shot.EndMs)
		if end > windowMS {
			break
		}
		scope.FirstEndMS = end
		scope.FirstShotCount = i + 1
	}
	if scope.FirstShotCount == 0 {
		return StoryboardSampleScope{}, ErrNoCompleteSampleShot
	}
	return scope, nil
}
