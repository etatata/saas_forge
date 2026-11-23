package assets

import "context"

func (s *Service) projectPageIDs(ctx context.Context, tx Store, wid, query, cursor string, limit int) ([]string, *string, error) {
	return tx.ListProjectIDs(ctx, wid, query, cursor, limit)
}
