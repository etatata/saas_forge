package catalogreadmodel

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/kernel"
	"errors"
)

// ReadExecutionSelection preserves the quote's immutable commercial specs.
// Current routing may select a different verified model only when the active
// capability/tier specs still equal those confirmed specs. Disabled candidates
// never gain a new POST permit; known original attempts recover independently.
func (s *Store) ReadExecutionSelection(ctx context.Context, capVersion, tierVersion, provider, account, region string) (facts.ExecutionSelection, error) {
	var out facts.ExecutionSelection
	e := s.tx.QueryRowContext(ctx, `SELECT c.id::text,cv.id::text,c.code,t.id::text,tv.id::text,a.id::text,av.id::text,r.id::text,rv.id::text,a.provider,a.model,rv.account_ref,rv.region
 FROM platform_capability_versions cv JOIN platform_capabilities c ON c.id=cv.capability_id
 JOIN platform_capability_tier_versions tv ON tv.id=$2 JOIN platform_capability_tiers t ON t.id=tv.tier_id AND t.capability_id=c.id
 JOIN platform_capability_versions current_cv ON current_cv.id=c.published_version_id AND current_cv.spec=cv.spec
 JOIN platform_capability_tier_versions current_tv ON current_tv.id=t.published_version_id AND current_tv.spec=tv.spec
 JOIN platform_routes r ON r.tier_id=t.id AND r.capability_id=c.id
 JOIN platform_route_versions rv ON rv.id=r.published_version_id AND rv.tier_id=t.id
 JOIN platform_model_tier_assignments a ON a.id=rv.assignment_id AND a.tier_id=t.id
 JOIN platform_model_tier_assignment_versions av ON av.id=a.published_version_id
 WHERE cv.id=$1 AND cv.state='published' AND tv.state='published' AND rv.state='published' AND av.state='published'
 AND c.status='active' AND t.status='active' AND r.status='active' AND a.status='active'
 AND a.provider=$3 AND rv.account_ref=$4 AND rv.region=$5
 ORDER BY av.priority,a.id,r.id LIMIT 1 FOR SHARE OF c,t,r,a`, capVersion, tierVersion, provider, account, region).Scan(&out.CapabilityID, &out.CapabilityVersionID, &out.CapabilityCode, &out.TierID, &out.TierVersionID, &out.AssignmentID, &out.AssignmentVersionID, &out.RouteID, &out.RouteVersionID, &out.Provider, &out.Model, &out.AccountRef, &out.Region)
	if errors.Is(e, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, e
}
