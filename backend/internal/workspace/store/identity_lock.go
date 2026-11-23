package workspacestore

import "context"

// LockIdentity orders internal metadata maintenance before business locks and
// the implicit parent lock taken by workspace foreign keys. It grants no access
// to a member, private input or a supplier capability.
func (s *Store) LockIdentity(ctx context.Context, wid string) error {
	var id string
	return mapError(s.q.QueryRowContext(ctx, `SELECT id::text FROM workspaces WHERE id=$1 FOR KEY SHARE`, wid).Scan(&id))
}
