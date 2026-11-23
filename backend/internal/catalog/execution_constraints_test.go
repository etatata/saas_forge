package catalog

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func executionFixture(mode string) ExecutionConstraints {
	c := ExecutionConstraints{Version: 1, Modes: ChoiceConstraint{State: "fixed", Values: []string{mode}}, AspectRatios: ChoiceConstraint{State: "fixed", Values: []string{"9:16"}}, Resolutions: ChoiceConstraint{State: "fixed", Values: []string{"720p"}}, Sizes: SizeConstraint{State: "unsupported"}, Seconds: NumberConstraint{State: "unsupported"}, PromptBytes: NumberConstraint{State: "range", Min: 1, Max: 3200}, OutputTokens: NumberConstraint{State: "unsupported"}}
	switch mode {
	case "text_json":
		c.PromptBytes.Max = 65536
		c.OutputTokens = NumberConstraint{State: "fixed", Values: []int{4096}}
	case "text_image":
		c.Sizes = SizeConstraint{State: "fixed", Values: []ImageSize{{Width: 928, Height: 1664}}}
	case "first_frame_video":
		c.Seconds = NumberConstraint{State: "set", Values: []int{2, 6}}
	}
	return c
}
func executionSpec(c ExecutionConstraints) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"execution": c})
	return raw
}
func TestExecutionConstraintsPlanQuoteRejectsUnknownAndFractionalNativeDuration(t *testing.T) {
	p := MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1, ScriptTierID: "11111111-1111-1111-1111-111111111111", KeyframeTierID: "22222222-2222-2222-2222-222222222222", VideoTierID: "33333333-3333-3333-3333-333333333333"}
	prices := map[string]TierPriceSnapshot{}
	for _, ref := range MarketingPlanTiers(p) {
		mode := map[string]string{"script": "text_json", "keyframe": "text_image", "video": "first_frame_video"}[ref.Stage]
		unit := map[string]string{"script": "request", "keyframe": "image", "video": "second"}[ref.Stage]
		spec := json.RawMessage(`{}`)
		if ref.Stage == "keyframe" {
			spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		prices[ref.TierID] = TierPriceSnapshot{TierID: ref.TierID, CapabilityCode: ref.CapabilityCode, Unit: unit, Spec: spec, CapabilitySpec: executionSpec(executionFixture(mode))}
	}
	if _, e := MarketingPlanLines(p, prices); e != nil {
		t.Fatal(e)
	}
	original := prices[p.ScriptTierID]
	missing := original
	missing.CapabilitySpec = json.RawMessage(`{}`)
	prices[p.ScriptTierID] = missing
	if _, e := MarketingPlanLines(p, prices); !errors.Is(e, ErrExecutionUnknown) {
		t.Fatal("unknown plan was quoted", e)
	}
	prices[p.ScriptTierID] = original
	p.DurationMs = "6001"
	if _, e := MarketingPlanLines(p, prices); e == nil {
		t.Fatal("fractional request was rounded")
	}
}
func TestExecutionConstraintsRequireExplicitKnownSupport(t *testing.T) {
	for _, mode := range []string{"text_json", "text_image", "first_frame_video"} {
		c := executionFixture(mode)
		decoded, e := InterpretExecutionConstraints(executionSpec(c), json.RawMessage(`{}`))
		if e != nil || decoded.Digest == "" {
			t.Fatal(mode, e)
		}
	}
	if _, e := InterpretExecutionConstraints(json.RawMessage(`{}`), json.RawMessage(`{}`)); !errors.Is(e, ErrExecutionUnknown) {
		t.Fatal("missing treated unlimited", e)
	}
	c := executionFixture("text_image")
	c.Modes.State = "unknown"
	c.Modes.Values = nil
	if _, e := InterpretExecutionConstraints(executionSpec(c), json.RawMessage(`{}`)); !errors.Is(e, ErrExecutionUnknown) {
		t.Fatal("unknown treated supported", e)
	}
	c = executionFixture("text_image")
	c.Modes = ChoiceConstraint{State: "unsupported"}
	if _, e := InterpretExecutionConstraints(executionSpec(c), json.RawMessage(`{}`)); !errors.Is(e, ErrExecutionUnsupported) {
		t.Fatal("unsupported treated unknown", e)
	}
}
func TestExecutionConstraintsKeepFixedAndFiniteSetAndRejectWidening(t *testing.T) {
	c := executionFixture("first_frame_video")
	raw := executionSpec(c)
	first, e := InterpretExecutionConstraints(raw, json.RawMessage(`{"providerResolutionTier":"720P"}`))
	if e != nil {
		t.Fatal(e)
	}
	again, e := InterpretExecutionConstraints(raw, json.RawMessage(`{"providerResolutionTier":"720P"}`))
	if e != nil || first.Digest != again.Digest {
		t.Fatal("unstable constraints", e)
	}
	if e = numberAllows(first.Constraints.Seconds, 6); e != nil {
		t.Fatal(e)
	}
	if e = numberAllows(first.Constraints.Seconds, 3); !errors.Is(e, ErrExecutionViolation) {
		t.Fatal("unsupported duration rounded", e)
	}
	wider := c
	wider.Seconds = NumberConstraint{State: "range", Min: 2, Max: 15}
	if _, e = InterpretExecutionConstraints(raw, executionSpec(wider)); !errors.Is(e, ErrExecutionViolation) {
		t.Fatal("tier widened capability", e)
	}
	if _, e = InterpretExecutionConstraints(raw, json.RawMessage(`{"providerResolutionTier":"1080P"}`)); !errors.Is(e, ErrExecutionViolation) {
		t.Fatal("fixed tier mismatch accepted", e)
	}
	unknown := json.RawMessage(strings.Replace(string(raw), `"version":1`, `"version":1,"unknownHardLimit":10`, 1))
	if _, e = InterpretExecutionConstraints(unknown, json.RawMessage(`{}`)); e == nil {
		t.Fatal("unknown execution field ignored")
	}
}
func TestVideoSecondsUsesFrozenFiniteSetWithoutRounding(t *testing.T) {
	c := executionFixture("first_frame_video")
	c.Seconds = NumberConstraint{State: "set", Values: []int{2, 4, 6}}
	for _, seconds := range []int{2, 4, 6} {
		if err := ValidateVideoSeconds(c, seconds); err != nil {
			t.Fatal(seconds, err)
		}
	}
	for _, seconds := range []int{0, 1, 3, 5, 7} {
		if err := ValidateVideoSeconds(c, seconds); !errors.Is(err, ErrExecutionViolation) {
			t.Fatal("native set widened", seconds, err)
		}
	}
	c.Seconds = NumberConstraint{State: "unknown"}
	if err := ValidateVideoSeconds(c, 6); !errors.Is(err, ErrExecutionUnknown) {
		t.Fatal("unknown native set accepted", err)
	}
}

func TestExecutionConstraintsValidateOriginalMarketingScope(t *testing.T) {
	p := MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}
	for _, item := range []struct{ stage, mode, spec string }{{"script", "text_json", `{"schemaVersion":1,"durationMs":"6000","aspectRatio":"9:16","resolution":"720p"}`}, {"keyframe", "text_image", `{"width":928,"height":1664}`}, {"video", "first_frame_video", `{"providerResolutionTier":"720P"}`}} {
		c, e := InterpretExecutionConstraints(executionSpec(executionFixture(item.mode)), json.RawMessage(item.spec))
		if e != nil {
			t.Fatal(e)
		}
		if e = ValidateExecutionPlan(p, item.stage, c.Constraints, json.RawMessage(item.spec)); e != nil {
			t.Fatal(item.stage, e)
		}
		bad := p
		bad.AspectRatio = "16:9"
		if e = ValidateExecutionPlan(bad, item.stage, c.Constraints, json.RawMessage(item.spec)); !errors.Is(e, ErrExecutionViolation) {
			t.Fatal("aspect conflict ignored", e)
		}
	}
	c := executionFixture("first_frame_video")
	p.MaxShots = 4
	p.MaxKeyframes = 4
	if e := ValidateExecutionPlan(p, "video", c, json.RawMessage(`{"providerResolutionTier":"720P"}`)); e == nil {
		t.Fatal("fractional/under-minimum shots silently adjusted")
	}
}
