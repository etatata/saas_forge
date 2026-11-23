package catalogreadmodel

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

func (s *Store) ReadMarketingPlanVersion(ctx context.Context, id string) (facts.MarketingPlanRecord, error) {
	var out facts.MarketingPlanRecord
	var plan, capabilities []byte
	err := s.tx.QueryRowContext(ctx, `SELECT v.marketing_plan,COALESCE((SELECT jsonb_agg(c.code ORDER BY vc.position) FROM platform_skill_version_capabilities vc JOIN platform_capabilities c ON c.id=vc.capability_id WHERE vc.skill_version_id=v.id),'[]') FROM platform_skill_versions v JOIN platform_skills s ON s.id=v.skill_id WHERE v.id=$1 AND v.state='published' AND v.workflow='marketing_video' AND s.status='active'`, id).Scan(&plan, &capabilities)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if len(plan) > 0 {
		if err = json.Unmarshal(plan, &out.Plan); err != nil {
			return out, err
		}
	}
	err = json.Unmarshal(capabilities, &out.Capabilities)
	return out, err
}
func (s *Store) LockPublishedTier(ctx context.Context, id string) error {
	// 保留能力 -> 档位 -> 价格的父级共享锁顺序，与发布保持一致。
	for _, query := range []string{
		`SELECT c.id FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id WHERE t.id=$1 FOR SHARE OF c`,
		`SELECT id FROM platform_capability_tiers WHERE id=$1 FOR SHARE`,
		`SELECT id FROM platform_tier_prices WHERE tier_id=$1 FOR SHARE`,
	} {
		if _, err := s.tx.ExecContext(ctx, query, id); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ReadPublishedTier(ctx context.Context, id string) (facts.TierPriceSnapshot, error) {
	var out facts.TierPriceSnapshot
	err := s.tx.QueryRowContext(ctx, `SELECT cv.id::text,cv.spec,c.code,t.id::text,tv.id::text,pv.id::text,pv.credits_per_unit::text,pv.unit,tv.spec FROM platform_capability_tiers t JOIN platform_capabilities c ON c.id=t.capability_id JOIN platform_capability_versions cv ON cv.id=c.published_version_id JOIN platform_capability_tier_versions tv ON tv.id=t.published_version_id JOIN platform_tier_prices p ON p.tier_id=t.id JOIN platform_tier_price_versions pv ON pv.id=p.published_version_id WHERE t.id=$1 AND c.status='active' AND c.published_version_id IS NOT NULL AND t.status='active' AND p.status='active' AND EXISTS(SELECT 1 FROM platform_routes r WHERE r.tier_id=t.id AND r.status='active' AND r.published_version_id IS NOT NULL)`, id).Scan(&out.CapabilityVersionID, &out.CapabilitySpec, &out.CapabilityCode, &out.TierID, &out.TierVersionID, &out.PriceVersionID, &out.CreditsPerUnit, &out.Unit, &out.Spec)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return out, err
}

const skillColumns = `s.id::text,s.code,COALESCE(v.display->'zh-CN'->>'name',''),v.id::text,COALESCE(v.workflow,''),v.production_profiles`

func (s *Store) findSkill(ctx context.Context, condition string, value string) (facts.SkillVersion, bool, error) {
	var out facts.SkillVersion
	var profiles []byte
	err := s.tx.QueryRowContext(ctx, `SELECT `+skillColumns+` FROM platform_skills s JOIN platform_skill_versions v ON v.skill_id=s.id WHERE s.status='active' AND v.state='published' AND `+condition+` FOR SHARE OF s`, value).Scan(&out.SkillID, &out.Code, &out.Name, &out.VersionID, &out.Workflow, &profiles)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err == nil && len(profiles) > 0 {
		err = json.Unmarshal(profiles, &out.ProductionProfiles)
	}
	return out, err == nil, err
}

// ReadPublishedSkillControl preserves the exact version even while its parent
// is disabled. The catalog domain decides whether this is a new or confirmed use.
func (s *Store) ReadPublishedSkillControl(ctx context.Context, id string) (facts.SkillVersion, string, bool, error) {
	var out facts.SkillVersion
	var status string
	var profiles []byte
	err := s.tx.QueryRowContext(ctx, `SELECT `+skillColumns+`,s.status FROM platform_skills s JOIN platform_skill_versions v ON v.skill_id=s.id WHERE v.state='published' AND v.id::text=$1 FOR SHARE OF s`, id).Scan(&out.SkillID, &out.Code, &out.Name, &out.VersionID, &out.Workflow, &profiles, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, "", false, nil
	}
	if err == nil && len(profiles) > 0 {
		err = json.Unmarshal(profiles, &out.ProductionProfiles)
	}
	return out, status, err == nil, err
}
func (s *Store) ReadCurrentPublishedSkill(ctx context.Context, code string) (facts.SkillVersion, bool, error) {
	return s.findSkill(ctx, `s.code=$1 AND v.id=s.published_version_id`, code)
}
func (s *Store) ReadPublishedSkillVersion(ctx context.Context, id string) (facts.SkillVersion, bool, error) {
	return s.findSkill(ctx, `v.id::text=$1`, id)
}
func (s *Store) ListPublishedSkills(ctx context.Context) ([]facts.SkillVersion, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+skillColumns+` FROM platform_skills s JOIN platform_skill_versions v ON v.id=s.published_version_id WHERE s.status='active' AND v.state='published' ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SkillVersion{}
	for rows.Next() {
		var row facts.SkillVersion
		var profiles []byte
		if err := rows.Scan(&row.SkillID, &row.Code, &row.Name, &row.VersionID, &row.Workflow, &profiles); err != nil {
			return nil, err
		}
		if len(profiles) > 0 {
			if err := json.Unmarshal(profiles, &row.ProductionProfiles); err != nil {
				return nil, err
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

var _ facts.TierPriceReader = (*Store)(nil)
var _ facts.SkillReader = (*Store)(nil)
