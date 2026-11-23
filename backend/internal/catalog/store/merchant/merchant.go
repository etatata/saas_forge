package catalogmerchantstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"time"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

func (s *Store) TemplateUsable(ctx context.Context, id string) (bool, error) {
	var usable bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_templates WHERE id::text=$1 AND status='active' AND listed AND published_version_id IS NOT NULL)`, id).Scan(&usable)
	return usable, err
}
func (s *Store) AddTemplateFavorite(ctx context.Context, wid, user, id string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO merchant_template_favorites(workspace_id,user_id,template_id,created_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, wid, user, id, at)
	return err
}
func (s *Store) ReadTemplateSource(ctx context.Context, id string) (facts.TemplateSource, bool, error) {
	var out facts.TemplateSource
	err := s.tx.QueryRowContext(ctx, `SELECT tv.id::text,tv.skill_version_id::text,tv.production_profile_key
 FROM platform_templates t JOIN platform_template_versions tv ON tv.id=t.published_version_id AND tv.template_id=t.id
 JOIN platform_skill_versions sv ON sv.id=tv.skill_version_id AND sv.skill_id=tv.skill_id
 JOIN platform_skills skill ON skill.id=sv.skill_id
 WHERE t.id=$1 AND tv.state='published' AND t.status='active' AND t.listed AND sv.state='published' AND skill.status='active'
 AND (tv.production_profile_key IS NULL OR EXISTS(SELECT 1 FROM jsonb_array_elements(sv.production_profiles) profile WHERE profile->>'key'=tv.production_profile_key))
 FOR SHARE OF t,skill`, id).Scan(&out.VersionID, &out.SkillVersionID, &out.ProductionProfileKey)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) AppendExploreAction(ctx context.Context, id, wid, user, template string, source facts.TemplateSource, action string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO merchant_explore_actions(id,workspace_id,user_id,template_id,source_version_id,applied_skill_version_id,action,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, wid, user, template, source.VersionID, source.SkillVersionID, action, at)
	return err
}
func scanExplore(rows *sql.Rows) ([]facts.ExploreItem, error) {
	defer rows.Close()
	out := []facts.ExploreItem{}
	for rows.Next() {
		var item facts.ExploreItem
		if err := rows.Scan(&item.TemplateID, &item.VersionID, &item.Code, &item.Category, &item.Title, &item.SkillID, &item.SkillVersionID, &item.Favorite, &item.Available, &item.HotFrom, &item.HotUntil); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func (s *Store) ReadExplore(ctx context.Context, wid, user, category, query string) ([]facts.ExploreItem, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT t.id::text,tv.id::text,t.code,tv.category,tv.title,tv.skill_id::text,tv.skill_version_id::text,
 EXISTS(SELECT 1 FROM merchant_template_favorites f WHERE f.workspace_id=$1 AND f.user_id=$2 AND f.template_id=t.id),
 (t.status='active' AND t.listed AND tv.state='published' AND (tv.category<>'hot' OR (now()>=tv.hot_from AND now()<tv.hot_until))),tv.hot_from,tv.hot_until
 FROM platform_templates t JOIN platform_template_versions tv ON tv.template_id=t.id AND tv.state='published'
 WHERE t.listed AND ($3='' OR tv.category=$3) AND ($4='' OR t.code ILIKE '%'||$4||'%' OR tv.title::text ILIKE '%'||$4||'%')
 AND (tv.category<>'hot' OR (now()>=tv.hot_from AND now()<tv.hot_until)) ORDER BY tv.created_at DESC,tv.id DESC`, wid, user, category, query)
	if err != nil {
		return nil, err
	}
	return scanExplore(rows)
}
func (s *Store) ReadTemplateFavorites(ctx context.Context, wid, user string) ([]facts.ExploreItem, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT t.id::text,tv.id::text,t.code,tv.category,tv.title,tv.skill_id::text,tv.skill_version_id::text,true,
 (t.status='active' AND t.listed AND tv.state='published' AND (tv.category<>'hot' OR (now()>=tv.hot_from AND now()<tv.hot_until))),tv.hot_from,tv.hot_until
 FROM merchant_template_favorites f JOIN platform_templates t ON t.id=f.template_id LEFT JOIN LATERAL (SELECT * FROM platform_template_versions v WHERE v.template_id=t.id AND v.state='published' ORDER BY v.version DESC LIMIT 1) tv ON true
 WHERE f.workspace_id=$1 AND f.user_id=$2 ORDER BY f.created_at DESC,f.template_id DESC`, wid, user)
	if err != nil {
		return nil, err
	}
	return scanExplore(rows)
}
func (s *Store) SkillPublished(ctx context.Context, id string) (bool, error) {
	var published bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_skills WHERE id::text=$1 AND status='active' AND published_version_id IS NOT NULL)`, id).Scan(&published)
	return published, err
}
func (s *Store) AddSkillFavorite(ctx context.Context, wid, user, id string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO merchant_skill_favorites(workspace_id,user_id,skill_id,created_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, wid, user, id, at)
	return err
}
func (s *Store) ReadSkillSearch(ctx context.Context, wid, user, query string) ([]facts.SkillResult, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT s.id::text,s.code,v.id::text,v.version,COALESCE(v.workflow,''),COALESCE(v.display->'zh-CN'->>'name',''),COALESCE(v.display->'zh-CN'->>'description',''),
 EXISTS(SELECT 1 FROM merchant_skill_favorites f WHERE f.workspace_id=$1 AND f.skill_id=s.id AND f.user_id=$2)
 FROM platform_skills s JOIN platform_skill_versions v ON v.id=s.published_version_id
 WHERE s.status='active' AND ($3='' OR s.code ILIKE '%'||$3||'%' OR v.display->'zh-CN'->>'name' ILIKE '%'||$3||'%') ORDER BY s.created_at DESC`, wid, user, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []facts.SkillResult
	for rows.Next() {
		var x facts.SkillResult
		if err := rows.Scan(&x.ID, &x.Code, &x.VersionID, &x.Version, &x.Workflow, &x.DisplayName, &x.Description, &x.Favorite); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) ReadMerchantSkill(ctx context.Context, id string, exact bool) (facts.PublishedSkillRecord, error) {
	condition := `v.id=s.published_version_id WHERE s.id::text=$1`
	if exact {
		condition = `v.skill_id=s.id WHERE v.id::text=$1 AND v.state='published'`
	}
	var out facts.PublishedSkillRecord
	var display, inputs, confirmations, capabilities, profiles []byte
	var workflow *string
	err := s.tx.QueryRowContext(ctx, `SELECT s.id::text,s.code,v.id::text,v.version,v.workflow,v.display,v.inputs,v.confirmations,v.published_at,
 COALESCE((SELECT jsonb_agg(c.code ORDER BY vc.position) FROM platform_skill_version_capabilities vc JOIN platform_capabilities c ON c.id=vc.capability_id WHERE vc.skill_version_id=v.id),'[]'),v.production_profiles
 FROM platform_skills s JOIN platform_skill_versions v ON `+condition+` AND s.status='active'`, id).Scan(&out.SkillID, &out.Code, &out.VersionID, &out.Version, &workflow, &display, &inputs, &confirmations, &out.PublishedAt, &capabilities, &profiles)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	out.PublishedAt = out.PublishedAt.UTC()
	out.Draft.Workflow = workflow
	if len(profiles) > 0 {
		if err := json.Unmarshal(profiles, &out.Draft.ProductionProfiles); err != nil {
			return out, err
		}
	}
	for _, part := range []struct {
		raw    []byte
		target any
	}{{display, &out.Draft.Display}, {inputs, &out.Draft.Inputs}, {confirmations, &out.Draft.Confirmations}, {capabilities, &out.Draft.Capabilities}} {
		if err := json.Unmarshal(part.raw, part.target); err != nil {
			return out, err
		}
	}
	return out, nil
}

var _ facts.MerchantStore = (*Store)(nil)
