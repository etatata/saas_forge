package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/kernel"
)

type ChoiceConstraint = facts.ChoiceConstraint
type NumberConstraint = facts.NumberConstraint
type ImageSize = facts.ImageSize
type SizeConstraint = facts.SizeConstraint
type ExecutionConstraints = facts.ExecutionConstraints
type ExecutionConstraintSnapshot = facts.ExecutionConstraintSnapshot

var ErrExecutionUnknown = facts.ErrExecutionUnknown
var ErrExecutionUnsupported = errors.New("execution input unsupported")
var ErrExecutionViolation = errors.New("execution constraint violation")
var ErrExecutionStopped = facts.ErrExecutionStopped

func executionError(kind error) error { return errors.Join(kernel.ErrInvalid, kind) }
func executionDigest(v any) string {
	raw, _ := json.Marshal(v)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func strictExecution(raw json.RawMessage) (ExecutionConstraints, error) {
	var c ExecutionConstraints
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil {
		return c, executionError(ErrExecutionViolation)
	}
	var trailing any
	if e := d.Decode(&trailing); e != io.EOF {
		return c, executionError(ErrExecutionViolation)
	}
	if c.Version != 1 {
		return c, executionError(ErrExecutionUnknown)
	}
	if e := validateExecution(c); e != nil {
		return c, e
	}
	return c, nil
}
func checkState(state string, count int, rangeAllowed bool) error {
	switch state {
	case "", "unknown":
		return executionError(ErrExecutionUnknown)
	case "unsupported":
		if count != 0 {
			return executionError(ErrExecutionViolation)
		}
	case "fixed":
		if count != 1 {
			return executionError(ErrExecutionViolation)
		}
	case "set":
		if count < 1 || count > 128 {
			return executionError(ErrExecutionViolation)
		}
	case "range":
		if !rangeAllowed || count != 0 {
			return executionError(ErrExecutionViolation)
		}
	default:
		return executionError(ErrExecutionUnknown)
	}
	return nil
}
func validateChoice(c ChoiceConstraint, allowed []string) error {
	if e := checkState(c.State, len(c.Values), false); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, v := range c.Values {
		if !slices.Contains(allowed, v) || seen[v] {
			return executionError(ErrExecutionViolation)
		}
		seen[v] = true
	}
	return nil
}
func validateNumber(c NumberConstraint) error {
	if e := checkState(c.State, len(c.Values), true); e != nil {
		return e
	}
	if c.State == "range" {
		if c.Min < 0 || c.Max < c.Min || c.Max > 1000000 {
			return executionError(ErrExecutionViolation)
		}
	} else if c.Min != 0 || c.Max != 0 {
		return executionError(ErrExecutionViolation)
	}
	seen := map[int]bool{}
	for _, v := range c.Values {
		if v < 0 || v > 1000000 || seen[v] {
			return executionError(ErrExecutionViolation)
		}
		seen[v] = true
	}
	return nil
}
func numberAllows(c NumberConstraint, n int) error {
	if e := validateNumber(c); e != nil {
		return e
	}
	if c.State == "unsupported" {
		return executionError(ErrExecutionUnsupported)
	}
	if c.State == "range" {
		if n >= c.Min && n <= c.Max {
			return nil
		}
	} else if slices.Contains(c.Values, n) {
		return nil
	}
	return executionError(ErrExecutionViolation)
}
func validateExecution(c ExecutionConstraints) error {
	for _, item := range []struct {
		c      ChoiceConstraint
		values []string
	}{{c.Modes, []string{"text_json", "text_image", "first_frame_video"}}, {c.AspectRatios, []string{"9:16", "16:9", "1:1"}}, {c.Resolutions, []string{"480p", "720p", "1080p", "4k"}}} {
		if e := validateChoice(item.c, item.values); e != nil {
			return e
		}
	}
	for _, n := range []NumberConstraint{c.Seconds, c.PromptBytes, c.OutputTokens} {
		if e := validateNumber(n); e != nil {
			return e
		}
	}
	if e := checkState(c.Sizes.State, len(c.Sizes.Values), false); e != nil {
		return e
	}
	seen := map[ImageSize]bool{}
	for _, size := range c.Sizes.Values {
		if size.Width < 1 || size.Height < 1 || size.Width > 4096 || size.Height > 4096 || seen[size] {
			return executionError(ErrExecutionViolation)
		}
		seen[size] = true
	}
	if c.Modes.State == "unsupported" {
		return executionError(ErrExecutionUnsupported)
	}
	return nil
}
func normalizeExecution(c ExecutionConstraints) ExecutionConstraints {
	c.Modes.Values = slices.Clone(c.Modes.Values)
	slices.Sort(c.Modes.Values)
	c.AspectRatios.Values = slices.Clone(c.AspectRatios.Values)
	slices.Sort(c.AspectRatios.Values)
	c.Resolutions.Values = slices.Clone(c.Resolutions.Values)
	slices.Sort(c.Resolutions.Values)
	c.Seconds.Values = slices.Clone(c.Seconds.Values)
	slices.Sort(c.Seconds.Values)
	c.PromptBytes.Values = slices.Clone(c.PromptBytes.Values)
	slices.Sort(c.PromptBytes.Values)
	c.OutputTokens.Values = slices.Clone(c.OutputTokens.Values)
	slices.Sort(c.OutputTokens.Values)
	c.Sizes.Values = slices.Clone(c.Sizes.Values)
	slices.SortFunc(c.Sizes.Values, func(a, b ImageSize) int {
		if a.Width != b.Width {
			return a.Width - b.Width
		}
		return a.Height - b.Height
	})
	return c
}
func subsetChoice(child, parent ChoiceConstraint) bool {
	if child.State == "unsupported" {
		return true
	}
	if parent.State == "unsupported" {
		return false
	}
	for _, s := range child.Values {
		if !slices.Contains(parent.Values, s) {
			return false
		}
	}
	return true
}
func subsetNumber(child, parent NumberConstraint) bool {
	if child.State == "unsupported" {
		return true
	}
	if parent.State == "unsupported" {
		return false
	}
	if child.State == "range" {
		if parent.State == "range" {
			return child.Min >= parent.Min && child.Max <= parent.Max
		}
		if child.Max-child.Min+1 > len(parent.Values) {
			return false
		}
		for n := child.Min; n <= child.Max; n++ {
			if !slices.Contains(parent.Values, n) {
				return false
			}
		}
		return true
	}
	for _, n := range child.Values {
		if numberAllows(parent, n) != nil {
			return false
		}
	}
	return true
}
func narrows(child, parent ExecutionConstraints) bool {
	for _, pair := range [][2]ChoiceConstraint{{child.Modes, parent.Modes}, {child.AspectRatios, parent.AspectRatios}, {child.Resolutions, parent.Resolutions}} {
		if !subsetChoice(pair[0], pair[1]) {
			return false
		}
	}
	for _, pair := range [][2]NumberConstraint{{child.Seconds, parent.Seconds}, {child.PromptBytes, parent.PromptBytes}, {child.OutputTokens, parent.OutputTokens}} {
		if !subsetNumber(pair[0], pair[1]) {
			return false
		}
	}
	if child.Sizes.State != "unsupported" {
		if parent.Sizes.State == "unsupported" {
			return false
		}
		for _, v := range child.Sizes.Values {
			if !slices.Contains(parent.Sizes.Values, v) {
				return false
			}
		}
	}
	return true
}
func InterpretExecutionConstraints(capabilitySpec, tierSpec json.RawMessage) (ExecutionConstraintSnapshot, error) {
	var out ExecutionConstraintSnapshot
	var cap, tier map[string]json.RawMessage
	if json.Unmarshal(capabilitySpec, &cap) != nil || json.Unmarshal(tierSpec, &tier) != nil {
		return out, executionError(ErrExecutionViolation)
	}
	if len(cap["execution"]) == 0 {
		return out, executionError(ErrExecutionUnknown)
	}
	c, e := strictExecution(cap["execution"])
	if e != nil {
		return out, e
	}
	if raw := tier["execution"]; len(raw) > 0 {
		child, e := strictExecution(raw)
		if e != nil {
			return out, e
		}
		if !narrows(child, c) {
			return out, executionError(ErrExecutionViolation)
		}
		c = child
	}
	if raw := tier["resolution"]; len(raw) > 0 {
		var value string
		if json.Unmarshal(raw, &value) != nil || choiceAllows(c.Resolutions, strings.ToLower(value)) != nil {
			return out, executionError(ErrExecutionViolation)
		}
	}
	if raw := tier["providerResolutionTier"]; len(raw) > 0 {
		var value string
		if json.Unmarshal(raw, &value) != nil || choiceAllows(c.Resolutions, strings.ToLower(value)) != nil {
			return out, executionError(ErrExecutionViolation)
		}
	}
	if raw := tier["aspectRatio"]; len(raw) > 0 {
		var value string
		if json.Unmarshal(raw, &value) != nil || choiceAllows(c.AspectRatios, value) != nil {
			return out, executionError(ErrExecutionViolation)
		}
	}
	if len(tier["width"]) > 0 || len(tier["height"]) > 0 {
		var size ImageSize
		if json.Unmarshal(tier["width"], &size.Width) != nil || json.Unmarshal(tier["height"], &size.Height) != nil || !slices.Contains(c.Sizes.Values, size) {
			return out, executionError(ErrExecutionViolation)
		}
	}
	out.Constraints = normalizeExecution(c)
	out.Digest = executionDigest(out.Constraints)
	return out, nil
}
func choiceAllows(c ChoiceConstraint, value string) error {
	if c.State == "" || c.State == "unknown" {
		return executionError(ErrExecutionUnknown)
	}
	if c.State == "unsupported" {
		return executionError(ErrExecutionUnsupported)
	}
	if !slices.Contains(c.Values, value) {
		return executionError(ErrExecutionViolation)
	}
	return nil
}
func ValidateExecutionPlan(p MarketingPlan, stage string, c ExecutionConstraints, spec json.RawMessage) error {
	if e := validateExecution(c); e != nil {
		return e
	}
	mode := map[string]string{"script": "text_json", "keyframe": "text_image", "video": "first_frame_video"}[stage]
	if mode == "" {
		return executionError(ErrExecutionUnsupported)
	}
	if e := choiceAllows(c.Modes, mode); e != nil {
		return e
	}
	if e := choiceAllows(c.AspectRatios, p.AspectRatio); e != nil {
		return e
	}
	if e := choiceAllows(c.Resolutions, strings.ToLower(p.Resolution)); e != nil {
		return e
	}
	var tier struct {
		Width, Height int
		DurationMs    string `json:"durationMs"`
	}
	if json.Unmarshal(spec, &tier) != nil {
		return executionError(ErrExecutionViolation)
	}
	if tier.DurationMs != "" && tier.DurationMs != p.DurationMs {
		return executionError(ErrExecutionViolation)
	}
	if stage == "keyframe" && !slices.Contains(c.Sizes.Values, ImageSize{Width: tier.Width, Height: tier.Height}) {
		return executionError(ErrExecutionViolation)
	}
	if stage == "video" {
		total, e := strconv.ParseInt(p.DurationMs, 10, 64)
		shots := min(p.MaxShots, p.MaxKeyframes)
		if e != nil || total < 1 || shots < 1 {
			return executionError(ErrExecutionViolation)
		}
		for n := 0; n < shots; n++ {
			ms := total*int64(n+1)/int64(shots) - total*int64(n)/int64(shots)
			if ms%1000 != 0 || numberAllows(c.Seconds, int(ms/1000)) != nil {
				return executionError(ErrExecutionViolation)
			}
		}
	}
	return nil
}

// ExecutionInput is the scalar part of an actual request. Media slot support
// is checked by the AI adapter; it never interprets catalog JSON itself.
type ExecutionInput struct {
	Mode, Resolution                                  string
	PromptBytes, Width, Height, Seconds, OutputTokens int
}

func ValidateExecutionInput(c ExecutionConstraints, in ExecutionInput) error {
	if e := validateExecution(c); e != nil {
		return e
	}
	if e := choiceAllows(c.Modes, in.Mode); e != nil {
		return e
	}
	if e := numberAllows(c.PromptBytes, in.PromptBytes); e != nil {
		return e
	}
	switch in.Mode {
	case "text_json":
		return numberAllows(c.OutputTokens, in.OutputTokens)
	case "text_image":
		if !slices.Contains(c.Sizes.Values, ImageSize{Width: in.Width, Height: in.Height}) {
			return executionError(ErrExecutionViolation)
		}
	case "first_frame_video":
		if e := ValidateVideoSeconds(c, in.Seconds); e != nil {
			return e
		}
		return choiceAllows(c.Resolutions, strings.ToLower(in.Resolution))
	default:
		return executionError(ErrExecutionUnsupported)
	}
	return nil
}

// ValidateVideoSeconds checks an actual planned request against the frozen
// capability/tier declaration. It does not infer a duration from a plan average.
func ValidateVideoSeconds(c ExecutionConstraints, seconds int) error {
	if e := validateExecution(c); e != nil {
		return e
	}
	if e := choiceAllows(c.Modes, "first_frame_video"); e != nil {
		return e
	}
	return numberAllows(c.Seconds, seconds)
}

// ResolveExecutionSnapshot interprets source facts read from the immutable
// verified release. It does not grant a route or create provider defaults.
func ResolveExecutionSnapshot(source facts.ExecutionConstraintSource) (ExecutionConstraintSnapshot, error) {
	out, e := InterpretExecutionConstraints(source.CapabilitySpec, source.TierSpec)
	if e != nil {
		return out, e
	}
	out.Selection = source.Selection
	out.VerificationID = source.VerificationID
	out.Digest = executionDigest(struct {
		Source      facts.ExecutionConstraintSource
		Constraints ExecutionConstraints
	}{source, out.Constraints})
	return out, nil
}
