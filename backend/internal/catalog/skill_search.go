package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"strings"
)

type SkillResult = facts.SkillResult

func (s *Service) FavoriteSkill(ctx context.Context, session identity.Session, wid, skillID string) error {
	return s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		published, err := store.SkillPublished(ctx, skillID)
		if err != nil {
			return err
		}
		if !published {
			return identity.ErrNotFound
		}
		return store.AddSkillFavorite(ctx, wid, session.UserID, skillID, s.now())
	})
}
func (s *Service) SearchSkills(ctx context.Context, session identity.Session, wid, query string) ([]SkillResult, error) {
	query = strings.TrimSpace(query)
	var out []SkillResult
	err := s.withMerchant(ctx, session, wid, func(store facts.MerchantStore) error {
		var err error
		out, err = store.ReadSkillSearch(ctx, wid, session.UserID, query)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Available = out[i].Workflow == "marketing_video"
		}
		return nil
	})
	return out, err
}
