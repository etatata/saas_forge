package creation

import (
	"context"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
)

func (s *Service) InputSkills(ctx context.Context, session identity.Session, wid string, versions ...string) ([]catalog.DraftSkill, error) {
	if !s.inputsEnabled() {
		return nil, ErrUnavailable
	}
	if len(versions) > 1 || (len(versions) == 1 && !projectID.MatchString(versions[0])) {
		return nil, identity.ErrInvalid
	}
	var out []catalog.DraftSkill
	err := s.withInputs(ctx, session, wid, func(store InputStore) error {
		if len(versions) == 1 {
			item, err := store.ReadSkill(ctx, versions[0])
			if err != nil {
				return err
			}
			out = []catalog.DraftSkill{}
			if item.VersionID != nil && *item.VersionID == versions[0] {
				out = append(out, item)
			}
			return nil
		}
		var err error
		out, err = store.ReadSkills(ctx)
		return err
	})
	return out, err
}
