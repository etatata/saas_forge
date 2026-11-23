package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"strings"
)

type TemplateAction = facts.TemplateAction
type ExploreItem = facts.ExploreItem
type ExploreAction = facts.ExploreAction

func (s *Service) FavoriteTemplate(ctx context.Context, session identity.Session, wid, templateID string) error {
	return s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		usable, err := store.TemplateUsable(ctx, templateID)
		if err != nil {
			return err
		}
		if !usable {
			return identity.ErrNotFound
		}
		return store.AddTemplateFavorite(ctx, wid, session.UserID, templateID, s.now())
	})
}
func (s *Service) UseTemplate(ctx context.Context, session identity.Session, wid, id, action string) (TemplateAction, error) {
	if action != "template" && action != "reference" {
		return TemplateAction{}, identity.ErrInvalid
	}
	var out TemplateAction
	err := s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		usable, err := store.TemplateUsable(ctx, id)
		if err != nil {
			return err
		}
		if !usable {
			return identity.ErrConflict
		}
		source, found, err := store.ReadTemplateSource(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			return identity.ErrConflict
		}
		if err = store.AppendExploreAction(ctx, identity.NewID(), wid, session.UserID, id, source, action, s.now()); err != nil {
			return err
		}
		out = TemplateAction{TemplateID: id, Action: action, SourceVersionID: source.VersionID, AppliedSkillVersionID: source.SkillVersionID, Generates: false}
		if source.ProductionProfileKey != nil {
			key := *source.ProductionProfileKey
			out.ProductionProfileKey = &key
		}
		return nil
	})
	return out, err
}
func (s *Service) ListExplore(ctx context.Context, session identity.Session, wid, category, query string) ([]ExploreItem, error) {
	if category != "" && category != "template" && category != "example" && category != "hot" {
		return nil, identity.ErrInvalid
	}
	query = strings.TrimSpace(query)
	out := []ExploreItem{}
	err := s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		var err error
		out, err = store.ReadExplore(ctx, wid, session.UserID, category, query)
		return err
	})
	return out, err
}
func (s *Service) ListTemplateFavorites(ctx context.Context, session identity.Session, wid string) ([]ExploreItem, error) {
	out := []ExploreItem{}
	err := s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		var err error
		out, err = store.ReadTemplateFavorites(ctx, wid, session.UserID)
		return err
	})
	return out, err
}
