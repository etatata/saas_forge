package application

import (
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func m1CompileContent(c creation.StoryboardContent, plan catalog.MarketingPlan, lines []billing.QuoteLineSnapshot, rule string, profiles ...*creation.ProductionProfileSource) (creation.CompiledStoryboard, error) {
	if len(profiles) > 1 {
		return creation.CompiledStoryboard{}, kernel.ErrInvalid
	}
	var profile *creation.ProductionProfileSource
	if len(profiles) == 1 {
		profile = profiles[0]
	}
	limits := creation.ShotCompileLimits{MaxShots: plan.MaxShots, MaxKeyframes: plan.MaxKeyframes, DurationMs: plan.DurationMs, AspectRatio: plan.AspectRatio, Resolution: plan.Resolution, VisualPromptBytes: 3200, MotionPromptBytes: 3200, SourceBytes: 3000}
	if rule == creation.NativeVideoRuleV1 {
		native, err := m1NativeVideoPlan(c, lines)
		if err != nil {
			return creation.CompiledStoryboard{}, err
		}
		limits.NativeSeconds = native.AllowedSeconds
		limits.NativeConstraintDigest = native.ConstraintDigest
	}
	return creation.CompileShots(creation.ShotCompileInput{ProductionProfile: profile, Content: c, RuleVersion: rule, Limits: limits, ConstraintDigest: m1Digest(struct {
		Plan  catalog.MarketingPlan
		Lines []billing.QuoteLineSnapshot
	}{plan, lines})})
}
func m1CompileScope(scope *m1GenerationScope, rule string) error {
	scope.compilationRule = rule
	if scope.line.CapabilityCode == "script.generate" {
		if scope.input.Request.LicenseRegion == nil {
			return creation.ErrRequestRegionRequired
		}
		template := m1ScriptTemplate(scope.plan, *scope.input.Request.LicenseRegion)
		prompt, e := creation.CompileScriptPrompt(rule, scope.input.Request.Prompt, template, scope.input.Request.ProductionProfile)
		if e != nil {
			return e
		}
		scope.scriptPrompt = prompt
		scope.compilationDigest = m1Digest(struct {
			Rule, Prompt string
			Plan         catalog.MarketingPlan
			Lines        []billing.QuoteLineSnapshot
		}{rule, prompt, scope.plan, scope.budget.Lines})
		if source := scope.input.Request.ProductionProfile; source != nil {
			profile, err := creation.CompileProductionProfile(rule, source)
			if err != nil {
				return err
			}
			scope.compilationDigest = m1Digest(struct {
				Base    string
				Profile *creation.ProductionProfileCompilation
			}{scope.compilationDigest, profile})
		}
		return nil
	}
	compiled, e := m1CompileContent(scope.document, scope.plan, scope.budget.Lines, rule, scope.input.Request.ProductionProfile)
	if e != nil {
		return e
	}
	shot, e := compiled.Shot(scope.shot.ID)
	if e != nil {
		return e
	}
	if m1Digest(shot.Source) != m1Digest(scope.shot) {
		return kernel.ErrConflict
	}
	scope.compiled = &shot
	scope.compilationDigest = shot.Digest
	return nil
}

// Standalone helpers are used for candidate validation and tests. Actual
// generation always compiles with its original quote/workflow limits above.
func m1StandaloneShot(c creation.StoryboardContent, shot creation.StoryboardShot) (creation.CompiledShot, error) {
	plan := catalog.MarketingPlan{DurationMs: c.DurationMs, AspectRatio: c.AspectRatio, Resolution: c.Resolution, MaxShots: 200, MaxKeyframes: 200}
	compiled, e := m1CompileContent(c, plan, nil, creation.ShotCompilerV1)
	if e != nil {
		return creation.CompiledShot{}, e
	}
	out, e := compiled.Shot(shot.ID)
	if e != nil {
		return out, e
	}
	if m1Digest(out.Source) != m1Digest(shot) {
		return out, kernel.ErrConflict
	}
	return out, nil
}
func m1ImagePrompt(c creation.StoryboardContent, shot creation.StoryboardShot) (string, error) {
	compiled, e := m1StandaloneShot(c, shot)
	return compiled.VisualPrompt, e
}
func m1VideoPrompt(c creation.StoryboardContent, shot creation.StoryboardShot) (string, error) {
	compiled, e := m1StandaloneShot(c, shot)
	return compiled.MotionPrompt, e
}
