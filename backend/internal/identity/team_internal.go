package identity

import (
	"context"
)

func (s *Service) inviterAllows(ctx context.Context, store Store, issuer, wid, role string) (bool, error) {
	return s.WorkspaceService(Session{}).InviterAllows(ctx, store.WorkspaceData(), issuer, wid, role)
}
