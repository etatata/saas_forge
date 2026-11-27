package workspacestore

import (
	"context"
	"saasforge.local/backend/internal/workspace"
)

func (s *Store) WorkspaceExists(ctx context.Context, wid string) (bool, error) {
	var found bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id=$1)`, wid).Scan(&found)
	return found, err
}

var _ workspace.ExistenceReader = (*Store)(nil)
