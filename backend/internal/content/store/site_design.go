package store

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/content"
)

type SiteDesignStore struct{ q Querier }

func NewSiteDesign(q Querier) *SiteDesignStore { return &SiteDesignStore{q: q} }

func (s *SiteDesignStore) SaveDraft(ctx context.Context, config content.SiteDesignConfig) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	if err := content.ValidateSiteDesign(config); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `INSERT INTO site_design_configs (environment, scope_type, scope_id, locale, theme_key, template_key, status, version, actor_id, reason, idempotency_key) VALUES ($1,$2,$3,$4,$5,$6,'draft',$7,NULLIF($8,'')::uuid,$9,$10) ON CONFLICT (environment, scope_type, scope_id, locale, idempotency_key) DO UPDATE SET theme_key=EXCLUDED.theme_key, template_key=EXCLUDED.template_key, status='draft', reason=EXCLUDED.reason, updated_at=now()`, config.Environment, config.ScopeType, config.ScopeID, config.Locale, config.ThemeKey, config.TemplateKey, config.Version, config.ActorID, config.Reason, config.IdempotencyKey)
	return err
}

func (s *SiteDesignStore) Publish(ctx context.Context, config content.SiteDesignConfig) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	if err := content.ValidateSiteDesign(config); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `WITH retired AS (UPDATE site_design_configs SET status='revoked', updated_at=now() WHERE environment=$1 AND scope_type=$2 AND scope_id=$3 AND locale=$4 AND status='published') UPDATE site_design_configs SET status='published', effective_at=now(), updated_at=now() WHERE environment=$1 AND scope_type=$2 AND scope_id=$3 AND locale=$4 AND version=$5 AND idempotency_key=$6`, config.Environment, config.ScopeType, config.ScopeID, config.Locale, config.Version, config.IdempotencyKey)
	return err
}
