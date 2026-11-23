package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"errors"
	"slices"
)

// readiness lists every unmet publication requirement of a skill version in a stable
// order: identifier, execution rule, input and confirmation structure, enabled-locale
// copy, then each required capability's publication, route and tier price.
func (s *Service) readiness(ctx context.Context, store facts.CapabilityReader, code string, v SkillVersion) ([]MissingItem, error) {
	missing := []MissingItem{}
	if _, err := normalizeProfiles(v.ProductionProfiles); err != nil || (v.ProductionProfiles != nil && (v.Workflow == nil || *v.Workflow != "marketing_video")) {
		missing = append(missing, MissingItem{Code: "production_profiles_invalid", Field: "productionProfiles"})
	}
	if !skillCodePattern.MatchString(code) {
		missing = append(missing, MissingItem{Code: "code_invalid", Field: "code"})
	}
	switch {
	case v.Workflow == nil:
		missing = append(missing, MissingItem{Code: "workflow_missing"})
	case !registeredWorkflow(*v.Workflow):
		missing = append(missing, MissingItem{Code: "workflow_unregistered", Field: *v.Workflow})
	}
	if len(v.Inputs) == 0 {
		missing = append(missing, MissingItem{Code: "inputs_missing"})
	}
	if len(v.Confirmations) == 0 {
		missing = append(missing, MissingItem{Code: "confirmations_missing"})
	}
	missing = append(missing, copyMissing(s.locales, v.SkillDraft)...)
	if len(v.Capabilities) == 0 {
		missing = append(missing, MissingItem{Code: "capabilities_missing"})
	}
	// A usable route needs an active published route on an active published tier; the
	// tier price must cover a routed tier (any tier of the capability when none is routed).
	dependencies, err := store.ReadCapabilityDependencies(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	for _, dependency := range dependencies {
		capability, published, routed := dependency.Code, dependency.Published, dependency.Routed
		priced := dependency.AnyTierPriced
		if routed {
			priced = dependency.RoutedTierPriced
		}
		if !published {
			missing = append(missing, MissingItem{Code: "capability_unpublished", Field: capability})
		}
		if !routed {
			missing = append(missing, MissingItem{Code: "route_missing", Field: capability})
		}
		if !priced {
			missing = append(missing, MissingItem{Code: "tier_price_missing", Field: capability})
		}
	}
	if v.MarketingPlan != nil {
		reader, ok := store.(interface {
			ReadMarketingPlanTier(context.Context, string) (TierPriceSnapshot, error)
		})
		if !ok {
			return append(missing, MissingItem{Code: "marketing_plan_unavailable"}), nil
		}
		prices := map[string]TierPriceSnapshot{}
		complete := true
		for _, ref := range MarketingPlanTiers(*v.MarketingPlan) {
			price, err := reader.ReadMarketingPlanTier(ctx, ref.TierID)
			if errors.Is(err, identity.ErrNotFound) {
				complete = false
				missing = append(missing, MissingItem{Code: "marketing_plan_tier_unavailable", Field: ref.Stage})
				continue
			}
			if err != nil {
				return nil, err
			}
			if price.CapabilityCode != ref.CapabilityCode || !slices.Contains(v.Capabilities, price.CapabilityCode) {
				missing = append(missing, MissingItem{Code: "marketing_plan_capability", Field: ref.Stage})
			}
			prices[ref.TierID] = price
		}
		if complete {
			if _, err := MarketingPlanLines(*v.MarketingPlan, prices); err != nil {
				missing = append(missing, MissingItem{Code: "marketing_plan_metering"})
			}
		}
	}
	return missing, nil
}
