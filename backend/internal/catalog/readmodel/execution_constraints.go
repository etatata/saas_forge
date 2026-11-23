package catalogreadmodel

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/catalog/facts"
)

// Confirmed work reads the release owning its original tier version, never the
// current commercial head. Disabled rows remain recoverable; emergencies do not.
func (s *Store) ReadExecutionSource(ctx context.Context, capVersion, tierVersion, provider, account, region string) (facts.ExecutionConstraintSource, error) {
	return s.readExecutionSource(ctx, capVersion, tierVersion, provider, account, region, "", "", "")
}

// A new covered repair must pass current readiness as well as frozen release
// verification. Ordinary recovery retains ReadFrozenExecutionSource semantics.
func (s *Store) ReadNewExecutionSource(ctx context.Context, capVersion, tierVersion, provider, account, region string) (facts.ExecutionConstraintSource, error) {
	x, e := s.ReadExecutionSelection(ctx, capVersion, tierVersion, provider, account, region)
	if e != nil {
		return facts.ExecutionConstraintSource{}, e
	}
	return s.readExecutionSource(ctx, capVersion, tierVersion, provider, account, region, x.AssignmentVersionID, x.RouteVersionID, "")
}
func (s *Store) ReadFrozenExecutionSource(ctx context.Context, x facts.ExecutionSelection, verification string) (facts.ExecutionConstraintSource, error) {
	out, e := s.readExecutionSource(ctx, x.CapabilityVersionID, x.TierVersionID, x.Provider, x.AccountRef, x.Region, x.AssignmentVersionID, x.RouteVersionID, verification)
	if e == nil && out.Selection != x {
		return out, facts.ErrExecutionUnknown
	}
	return out, e
}
func (s *Store) readExecutionSource(ctx context.Context, cv, tv, provider, account, region, av, rv, verification string) (facts.ExecutionConstraintSource, error) {
	var out facts.ExecutionConstraintSource
	x := &out.Selection
	var capSpec, tierSpec []byte
	e := s.tx.QueryRowContext(ctx, `SELECT c.id::text,cv.id::text,c.code,t.id::text,tv.id::text,a.id::text,av.id::text,r.id::text,rv.id::text,a.provider,a.model,rv.account_ref,rv.region,v.id::text,cv.spec,tv.spec
 FROM platform_capability_versions cv JOIN platform_capabilities c ON c.id=cv.capability_id
 JOIN platform_capability_tier_versions tv ON tv.id=$2 JOIN platform_capability_tiers t ON t.id=tv.tier_id AND t.capability_id=c.id
 JOIN platform_tier_releases rel ON rel.capability_version_id=cv.id AND rel.tier_version_id=tv.id AND rel.state='published'
 JOIN platform_tier_release_models rm ON rm.release_id=rel.id
 JOIN platform_model_tier_assignment_versions av ON av.id=rm.assignment_version_id AND av.state='published'
 JOIN platform_model_tier_assignments a ON a.id=av.assignment_id AND a.tier_id=t.id
 JOIN platform_route_versions rv ON rv.id=rm.route_version_id AND rv.state='published' AND rv.assignment_id=a.id AND rv.tier_id=t.id
 JOIN platform_routes r ON r.id=rv.route_id AND r.tier_id=t.id AND r.capability_id=c.id
 JOIN platform_catalog_verifications v ON v.id=rm.verification_id AND v.state='verified'
 WHERE cv.id=$1 AND cv.state='published' AND tv.state='published'
 AND a.provider=$3 AND rv.account_ref=$4 AND rv.region=$5
 AND ($6='' OR av.id::text=$6) AND ($7='' OR rv.id::text=$7) AND ($8='' OR v.id::text=$8)
 AND v.capability_code=c.code AND v.provider=a.provider AND v.model=a.model AND v.account_ref=rv.account_ref AND v.region=rv.region
 AND ((v.object_kind='capability' AND v.object_id=c.id) OR (v.object_kind='route' AND (v.object_id=r.id OR v.object_id=rv.id)))
 AND v.input_spec @> cv.spec AND v.output_spec @> cv.spec AND v.input_spec @> tv.spec AND v.output_spec @> tv.spec
 ORDER BY av.priority,a.id,r.id LIMIT 1 FOR SHARE OF c,t,a,r`, cv, tv, provider, account, region, av, rv, verification).Scan(&x.CapabilityID, &x.CapabilityVersionID, &x.CapabilityCode, &x.TierID, &x.TierVersionID, &x.AssignmentID, &x.AssignmentVersionID, &x.RouteID, &x.RouteVersionID, &x.Provider, &x.Model, &x.AccountRef, &x.Region, &out.VerificationID, &capSpec, &tierSpec)
	if errors.Is(e, sql.ErrNoRows) {
		return out, facts.ErrExecutionUnknown
	}
	if e != nil {
		return out, e
	}
	if e = s.CheckExecutionStatus(ctx, *x, ""); e != nil {
		return out, e
	}
	out.CapabilitySpec = capSpec
	out.TierSpec = tierSpec
	return out, nil
}

// Every actual outbound operation checks the stable emergency switch under
// shared locks. Ordinary disabled status only blocks new intents/readiness.
func (s *Store) CheckExecutionStatus(ctx context.Context, x facts.ExecutionSelection, skillVersion string) error {
	var c, t, a, r string
	e := s.tx.QueryRowContext(ctx, `SELECT c.status,t.status,a.status,r.status FROM platform_capabilities c JOIN platform_capability_tiers t ON t.id=$2 AND t.capability_id=c.id JOIN platform_model_tier_assignments a ON a.id=$3 AND a.tier_id=t.id JOIN platform_routes r ON r.id=$4 AND r.tier_id=t.id WHERE c.id=$1 FOR SHARE OF c,t,a,r`, x.CapabilityID, x.TierID, x.AssignmentID, x.RouteID).Scan(&c, &t, &a, &r)
	if errors.Is(e, sql.ErrNoRows) {
		return facts.ErrExecutionUnknown
	}
	if e != nil {
		return e
	}
	for _, status := range []string{c, t, a, r} {
		if status == "emergency_stopped" {
			return facts.ErrExecutionStopped
		}
	}
	if skillVersion != "" {
		var status string
		e = s.tx.QueryRowContext(ctx, `SELECT s.status FROM platform_skill_versions v JOIN platform_skills s ON s.id=v.skill_id WHERE v.id=$1 FOR SHARE OF s`, skillVersion).Scan(&status)
		if e != nil {
			return e
		}
		if status == "emergency_stopped" {
			return facts.ErrExecutionStopped
		}
	}
	return nil
}

func (s *Store) CheckExecutionPriceStatus(ctx context.Context, version, tier string) error {
	var status string
	e := s.tx.QueryRowContext(ctx, `SELECT p.status FROM platform_tier_price_versions v JOIN platform_tier_prices p ON p.id=v.price_id WHERE v.id=$1 AND p.tier_id=$2 AND v.state='published' FOR SHARE OF p`, version, tier).Scan(&status)
	if errors.Is(e, sql.ErrNoRows) {
		return facts.ErrExecutionUnknown
	}
	if e != nil {
		return e
	}
	if status == "emergency_stopped" {
		return facts.ErrExecutionStopped
	}
	return nil
}
