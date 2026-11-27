package store

import (
	"context"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/identity/store/workspacedata"
)

func (s *Store) WorkspaceData() facts.WorkspaceData { return workspacedata.New(s.q) }
func (s *Store) SetDefaultWorkspace(ctx context.Context, uid, wid string, onlyEmpty bool) error {
	query := "UPDATE merchant_users SET default_workspace_id=$1 WHERE id=$2"
	if onlyEmpty {
		query += " AND default_workspace_id IS NULL"
	}
	_, err := s.q.ExecContext(ctx, query, wid, uid)
	return err
}
func (s *Store) SwitchDefaultWorkspace(ctx context.Context, uid, old string, next *string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE merchant_users SET default_workspace_id=$1 WHERE id::text=$2 AND default_workspace_id::text=$3", next, uid, old)
	return err
}
func (s *Store) LockRegistrationEmail(ctx context.Context, key string) error {
	_, err := s.q.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	return err
}
