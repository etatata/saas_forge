package catalog

import (
	"dianying.local/backend/internal/catalog/facts"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
)

type SkillDisplay = facts.SkillDisplay
type SkillInput = facts.SkillInput
type SkillConfirmation = facts.SkillConfirmation
type SkillDraft = facts.SkillDraft

var (
	uuidPattern       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	skillCodePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
	capabilityPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	fieldKeyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	revisionPattern   = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
	inputKinds        = []string{"text", "image", "video", "audio"}
)

const (
	maxNameRunes        = 60
	maxDescriptionRunes = 500
	maxLabelRunes       = 60
	maxInputs           = 20
	maxConfirmations    = 10
	maxCapabilities     = 10
)

func validUUID(id string) bool { return uuidPattern.MatchString(id) }

func cleanText(value string, limit int, multiline bool) (string, bool) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > limit {
		return "", false
	}
	bad := strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) && !(multiline && r == '\n') })
	return value, !bad
}

func cleanLabels(labels map[string]string) (map[string]string, bool) {
	out := map[string]string{}
	for locale, label := range labels {
		if !slices.Contains(SupportedLocales, locale) {
			return nil, false
		}
		clean, ok := cleanText(label, maxLabelRunes, false)
		if !ok {
			return nil, false
		}
		if clean != "" {
			out[locale] = clean
		}
	}
	return out, true
}

// normalizeDraft checks structure only (types, sizes, registered workflow, unique keys)
// and trims text; empty copy is kept as missing so the draft can still be saved.
func normalizeDraft(in SkillDraft) (SkillDraft, error) {
	profiles, err := normalizeProfiles(in.ProductionProfiles)
	if err != nil {
		return SkillDraft{}, err
	}
	out := SkillDraft{ProductionProfiles: profiles, Display: map[string]SkillDisplay{}, Capabilities: []string{}, Inputs: []SkillInput{}, Confirmations: []SkillConfirmation{}}
	if in.MarketingPlan != nil {
		if in.Workflow == nil || *in.Workflow != "marketing_video" || ValidateMarketingPlan(*in.MarketingPlan) != nil {
			return SkillDraft{}, identity.ErrInvalid
		}
		copy := *in.MarketingPlan
		if copy.VoiceTierID != nil {
			id := *copy.VoiceTierID
			copy.VoiceTierID = &id
		}
		out.MarketingPlan = &copy
	}
	if in.Workflow != nil {
		if !registeredWorkflow(*in.Workflow) {
			return SkillDraft{}, identity.ErrInvalid
		}
		w := *in.Workflow
		out.Workflow = &w
	}
	if len(in.Capabilities) > maxCapabilities || len(in.Inputs) > maxInputs || len(in.Confirmations) > maxConfirmations {
		return SkillDraft{}, identity.ErrInvalid
	}
	for _, code := range in.Capabilities {
		if len(code) > 64 || !capabilityPattern.MatchString(code) || slices.Contains(out.Capabilities, code) {
			return SkillDraft{}, identity.ErrInvalid
		}
		out.Capabilities = append(out.Capabilities, code)
	}
	for locale, display := range in.Display {
		name, okName := cleanText(display.Name, maxNameRunes, false)
		description, okDescription := cleanText(display.Description, maxDescriptionRunes, true)
		if !slices.Contains(SupportedLocales, locale) || !okName || !okDescription {
			return SkillDraft{}, identity.ErrInvalid
		}
		out.Display[locale] = SkillDisplay{Name: name, Description: description}
	}
	keys := map[string]bool{}
	for _, input := range in.Inputs {
		labels, ok := cleanLabels(input.Labels)
		if !ok || !fieldKeyPattern.MatchString(input.Key) || keys[input.Key] || !slices.Contains(inputKinds, input.Kind) {
			return SkillDraft{}, identity.ErrInvalid
		}
		keys[input.Key] = true
		out.Inputs = append(out.Inputs, SkillInput{Key: input.Key, Kind: input.Kind, Required: input.Required, Labels: labels})
	}
	keys = map[string]bool{}
	for _, node := range in.Confirmations {
		labels, ok := cleanLabels(node.Labels)
		if !ok || !fieldKeyPattern.MatchString(node.Key) || keys[node.Key] {
			return SkillDraft{}, identity.ErrInvalid
		}
		keys[node.Key] = true
		out.Confirmations = append(out.Confirmations, SkillConfirmation{Key: node.Key, Labels: labels})
	}
	return out, nil
}

// copyMissing lists the enabled-locale copy a version lacks, in a stable order.
func copyMissing(locales []string, d SkillDraft) []MissingItem {
	var out []MissingItem
	for _, locale := range locales {
		display := d.Display[locale]
		if display.Name == "" {
			out = append(out, MissingItem{Code: "copy_missing", Field: locale + ".name"})
		}
		if display.Description == "" {
			out = append(out, MissingItem{Code: "copy_missing", Field: locale + ".description"})
		}
		for _, input := range d.Inputs {
			if input.Labels[locale] == "" {
				out = append(out, MissingItem{Code: "copy_missing", Field: locale + ".inputs." + input.Key})
			}
		}
		for _, node := range d.Confirmations {
			if node.Labels[locale] == "" {
				out = append(out, MissingItem{Code: "copy_missing", Field: locale + ".confirmations." + node.Key})
			}
		}
	}
	return out
}
