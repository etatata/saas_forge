package creation

import (
	"reflect"
	"strconv"

	"dianying.local/backend/internal/identity"
)

const NativeVideoRuleV1 = "voice-timeline-v1"

type NativeVideoShot struct {
	ShotID        string `json:"shotId"`
	EditStartMs   string `json:"editStartMs"`
	EditEndMs     string `json:"editEndMs"`
	NativeSeconds int    `json:"nativeSeconds"`
	SourceStartMs string `json:"sourceStartMs"`
	SourceEndMs   string `json:"sourceEndMs"`
}
type NativeVideoPlan struct {
	RuleVersion        string            `json:"ruleVersion"`
	SourceDigest       string            `json:"sourceDigest"`
	ConstraintDigest   string            `json:"constraintDigest"`
	AllowedSeconds     []int             `json:"allowedSeconds"`
	TotalNativeSeconds string            `json:"totalNativeSeconds"`
	Shots              []NativeVideoShot `json:"shots"`
	Digest             string            `json:"digest"`
}

// PlanNativeVideo proposes declared requests and source crops without touching
// the editing timeline. Allowed seconds come from frozen catalog facts, never
// a model-name table or a nearest-duration fallback.
func PlanNativeVideo(c StoryboardContent, seconds []int, constraintDigest string) (NativeVideoPlan, error) {
	var out NativeVideoPlan
	if c.SchemaVersion != 2 || len(seconds) == 0 || len(seconds) > 128 || !storyboardSHA(constraintDigest) {
		return out, identity.ErrInvalid
	}
	previous := 0
	for _, n := range seconds {
		if n <= previous || n > 600 {
			return out, identity.ErrInvalid
		}
		previous = n
	}
	base := c
	base.NativeVideoPlan = nil
	digest, err := ValidateStoryboardContent(base)
	if err != nil {
		return out, err
	}
	if err = RequireNarrationAlignments(base); err != nil {
		return out, err
	}
	out = NativeVideoPlan{RuleVersion: NativeVideoRuleV1, SourceDigest: digest, ConstraintDigest: constraintDigest, AllowedSeconds: append([]int(nil), seconds...), Shots: []NativeVideoShot{}}
	total := int64(0)
	for _, shot := range c.Shots {
		start, _ := documentInteger(shot.StartMs)
		end, _ := documentInteger(shot.EndMs)
		chosen := 0
		for _, n := range seconds {
			if int64(n)*1000 >= end-start {
				chosen = n
				break
			}
		}
		if chosen == 0 {
			return NativeVideoPlan{}, identity.ErrInvalid
		}
		total += int64(chosen)
		out.Shots = append(out.Shots, NativeVideoShot{ShotID: shot.ID, EditStartMs: shot.StartMs, EditEndMs: shot.EndMs, NativeSeconds: chosen, SourceStartMs: "0", SourceEndMs: strconv.FormatInt(end-start, 10)})
	}
	out.TotalNativeSeconds = strconv.FormatInt(total, 10)
	out.Digest = shotDigest(out)
	return out, nil
}

func validateNativeVideoPlan(c StoryboardContent) error {
	if c.NativeVideoPlan == nil {
		return nil
	}
	if c.SchemaVersion != 2 || c.NativeVideoPlan.RuleVersion != NativeVideoRuleV1 {
		return identity.ErrInvalid
	}
	rebuilt, err := PlanNativeVideo(c, c.NativeVideoPlan.AllowedSeconds, c.NativeVideoPlan.ConstraintDigest)
	if err != nil || !reflect.DeepEqual(rebuilt, *c.NativeVideoPlan) {
		return identity.ErrConflict
	}
	return nil
}
