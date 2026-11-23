package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"time"
)

// PublishedSkill is the merchant view of one published skill version. It carries no
// routing, provider account or pricing data.
type PublishedSkill struct {
	SkillID      string       `json:"skillId"`
	Code         string       `json:"code"`
	VersionID    string       `json:"versionId"`
	Version      int          `json:"version"`
	Workflow     string       `json:"workflow"`
	Capabilities []string     `json:"capabilities"`
	Locales      []LocaleView `json:"locales"`
	PublishedAt  time.Time    `json:"publishedAt"`
}

// PublishedSkill resolves the current published version for new requests. Drafts,
// never-published skills and inactive skills are indistinguishable from unknown ids.
func (s *Service) PublishedSkill(ctx context.Context, session identity.Session, wid, skillID string) (PublishedSkill, error) {
	return s.published(ctx, session, wid, skillID, false)
}

// PublishedSkillVersion reads the exact published version retained by an earlier reference.
func (s *Service) PublishedSkillVersion(ctx context.Context, session identity.Session, wid, versionID string) (PublishedSkill, error) {
	return s.published(ctx, session, wid, versionID, true)
}
func (s *Service) published(ctx context.Context, session identity.Session, wid, id string, exact bool) (PublishedSkill, error) {
	var out PublishedSkill
	err := s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		if !validUUID(id) {
			return identity.ErrNotFound
		}
		v, err := store.ReadMerchantSkill(ctx, id, exact)
		if err != nil {
			return err
		}
		out = PublishedSkill{SkillID: v.SkillID, Code: v.Code, VersionID: v.VersionID, Version: v.Version, Capabilities: v.Draft.Capabilities, Locales: s.localeViews(v.Draft), PublishedAt: v.PublishedAt}
		if v.Draft.Workflow != nil {
			out.Workflow = *v.Draft.Workflow
		}
		return nil
	})
	return out, err
}
