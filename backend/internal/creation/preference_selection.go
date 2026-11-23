package creation

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/kernel"
)

type PreferenceConflictChoice struct {
	Described string `json:"described"`
	Selected  string `json:"selected"`
}
type PreferenceReview struct {
	SupportDigest string                              `json:"supportDigest"`
	Conflicts     map[string]PreferenceConflictChoice `json:"conflicts"`
}

var preferenceAspect = regexp.MustCompile(`(?:^|[^0-9])([0-9]{1,2}:[0-9]{1,2})(?:[^0-9]|$)`)
var preferenceDuration = regexp.MustCompile(`(?i)(?:^|[^0-9.])([0-9]{1,3}(?:\.[0-9]{1,3})?)\s*(?:秒|s(?:econds?)?)(?:[^a-z0-9]|$)`)
var preferenceResolution = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(480p|720p|1080p|4k)(?:[^a-z0-9]|$)`)

func describedPreferences(prompt string) map[string]string {
	out := map[string]string{}
	if match := preferenceAspect.FindStringSubmatch(prompt); len(match) > 1 {
		out["aspectRatio"] = match[1]
	}
	if match := preferenceDuration.FindStringSubmatch(prompt); len(match) > 1 {
		parts := strings.SplitN(match[1], ".", 2)
		n, _ := strconv.Atoi(parts[0])
		value := strconv.Itoa(n)
		if len(parts) == 2 {
			if fraction := strings.TrimRight(parts[1], "0"); fraction != "" {
				value += "." + fraction
			}
		}
		out["duration"] = value + "s"
	}
	if match := preferenceResolution.FindStringSubmatch(prompt); len(match) > 1 {
		out["resolution"] = strings.ToLower(match[1])
	}
	return out
}

func preferenceValues(c catalog.PreferenceCombination) map[string]string {
	return map[string]string{"aspectRatio": c.AspectRatio, "duration": c.Duration, "resolution": c.Resolution}
}
func preferenceCombination(values map[string]string) catalog.PreferenceCombination {
	return catalog.PreferenceCombination{AspectRatio: values["aspectRatio"], Duration: values["duration"], Resolution: values["resolution"]}
}

// ValidatePreferenceSelection is a new-intent check. Historical quote replay
// and confirmed execution continue using their original snapshots.
func ValidatePreferenceSelection(in InputContent, support catalog.PreferenceSupport) error {
	if support.Status != "supported" || support.Recommended == nil || len(support.Combinations) == 0 || len(support.Digest) != 64 {
		return ErrUnavailable
	}
	if in.SkillVersionID != nil && *in.SkillVersionID != support.SkillVersionID {
		return kernel.ErrConflict
	}
	values := preferenceValues(*support.Recommended)
	described := describedPreferences(in.Prompt)
	selected := map[string]string{}
	var review *PreferenceReview
	for field, raw := range in.Preferences {
		if field == "_review" {
			review = &PreferenceReview{}
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(review); err != nil || review.Conflicts == nil || len(review.Conflicts) > 3 {
				return kernel.ErrInvalid
			}
			continue
		}
		if _, ok := values[field]; !ok {
			// Legacy opaque metadata stays private input; it is never interpreted
			// as a model parameter or an override of the published plan.
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return kernel.ErrInvalid
		}
		if (field == "duration" && value == "smart_duration") || (field != "duration" && value == "auto") {
			continue
		}
		selected[field] = value
	}
	for field, value := range described {
		values[field] = value
	}
	for field, value := range selected {
		values[field] = value
	}
	if !slices.Contains(support.Combinations, preferenceCombination(values)) {
		return kernel.ErrInvalid
	}
	if len(selected) > 0 && review == nil {
		return kernel.ErrInvalid
	}
	if review != nil && review.SupportDigest != support.Digest {
		return kernel.ErrConflict
	}
	conflicts := map[string]PreferenceConflictChoice{}
	for field, value := range selected {
		fromPrompt, has := described[field]
		if !has || value == fromPrompt {
			continue
		}
		alternative := preferenceCombination(values)
		switch field {
		case "aspectRatio":
			alternative.AspectRatio = fromPrompt
		case "duration":
			alternative.Duration = fromPrompt
		case "resolution":
			alternative.Resolution = fromPrompt
		}
		if !slices.Contains(support.Combinations, alternative) {
			return kernel.ErrInvalid
		}
		choice := PreferenceConflictChoice{Described: fromPrompt, Selected: value}
		if review == nil || review.Conflicts[field] != choice {
			return kernel.ErrInvalid
		}
		conflicts[field] = choice
	}
	if review != nil {
		for field, choice := range review.Conflicts {
			if current, ok := conflicts[field]; !ok || current != choice {
				return kernel.ErrConflict
			}
		}
	}
	return nil
}
