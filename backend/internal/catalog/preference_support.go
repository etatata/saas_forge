package catalog

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/kernel"
)

type PreferenceCombination = facts.PreferenceCombination
type PreferenceSourceVersion = facts.PreferenceSourceVersion
type PreferenceSupport = facts.PreferenceSupport

// BuildPreferenceSupport uses the same plan check as quotation. A model's
// wider native support cannot widen the merchant's published skill plan.
func BuildPreferenceSupport(version string, plan *MarketingPlan, prices map[string]TierPriceSnapshot) PreferenceSupport {
	out := PreferenceSupport{Status: "unknown", SkillVersionID: version, Combinations: []PreferenceCombination{}, Sources: []PreferenceSourceVersion{}}
	if !validUUID(version) || plan == nil {
		return out
	}
	if _, err := MarketingPlanLines(*plan, prices); err != nil {
		if !errors.Is(err, ErrExecutionUnknown) {
			out.Status = "unavailable"
		}
		return out
	}
	for _, ref := range MarketingPlanTiers(*plan) {
		price := prices[ref.TierID]
		if !validUUID(price.CapabilityVersionID) || !validUUID(price.TierVersionID) {
			return out
		}
		digest := executionDigest(price.CapabilitySpec)
		if ref.Stage != "voice" {
			snapshot, err := InterpretExecutionConstraints(price.CapabilitySpec, price.Spec)
			if err != nil {
				return out
			}
			digest = snapshot.Digest
		}
		out.Sources = append(out.Sources, PreferenceSourceVersion{CapabilityVersionID: price.CapabilityVersionID, TierVersionID: price.TierVersionID, ConstraintDigest: digest})
	}
	ms, _ := strconv.ParseInt(plan.DurationMs, 10, 64)
	duration := strconv.FormatInt(ms/1000, 10)
	if ms%1000 != 0 {
		duration += "." + strings.TrimRight(strconv.FormatInt(1000+ms%1000, 10)[1:], "0")
	}
	combo := PreferenceCombination{AspectRatio: plan.AspectRatio, Duration: duration + "s", Resolution: plan.Resolution}
	out.Status, out.Recommended = "supported", &combo
	out.Combinations = []PreferenceCombination{combo}
	out.Digest = executionDigest(struct {
		Version string
		Plan    MarketingPlan
		Sources []PreferenceSourceVersion
	}{version, *plan, out.Sources})
	return out
}

func enrichPreferenceSupport(ctx context.Context, store facts.SkillReader, skill *DraftSkill) error {
	reader, ok := store.(facts.PreferenceSupportReader)
	if !ok || skill.VersionID == nil || skill.Workflow != "marketing_video" {
		return nil
	}
	version := *skill.VersionID
	configured, err := reader.ReadMarketingPlanVersion(ctx, version)
	if errors.Is(err, kernel.ErrNotFound) {
		view := PreferenceSupport{Status: "unavailable", SkillVersionID: version, Combinations: []PreferenceCombination{}, Sources: []PreferenceSourceVersion{}}
		skill.PreferenceSupport = &view
		return nil
	}
	if err != nil {
		return err
	}
	prices := map[string]TierPriceSnapshot{}
	if configured.Plan != nil {
		if ValidateMarketingPlan(*configured.Plan) == nil {
			skill.SamplePolicy = configured.Plan.SamplePolicy
		}
		ids := []string{}
		for _, ref := range MarketingPlanTiers(*configured.Plan) {
			ids = append(ids, ref.TierID)
		}
		sort.Strings(ids)
		for _, id := range ids {
			price, e := ReadTierPriceSnapshot(ctx, reader, id)
			if errors.Is(e, kernel.ErrNotFound) {
				break
			}
			if e != nil {
				return e
			}
			if !slices.Contains(configured.Capabilities, price.CapabilityCode) {
				break
			}
			prices[id] = price
		}
	}
	view := BuildPreferenceSupport(version, configured.Plan, prices)
	skill.PreferenceSupport = &view
	return nil
}
