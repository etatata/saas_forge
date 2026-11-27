package workspacestore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/workspace"
	"errors"
)

type Queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type Store struct{ q Queryer }

func New(q Queryer) *Store { return &Store{q: q} }
func mapError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.ErrNotFound
	}
	return err
}
func (s *Store) NameAndRole(ctx context.Context, uid, wid string, lock bool) (string, string, error) {
	query := "SELECT name FROM workspaces WHERE id::text=$1"
	if lock {
		query += " FOR UPDATE"
	}
	var name, role string
	if err := mapError(s.q.QueryRowContext(ctx, query, wid).Scan(&name)); err != nil {
		return "", "", err
	}
	if err := s.MemberRole(ctx, wid, uid, &role); err != nil {
		return "", "", err
	}
	return name, role, nil
}

type Workspace = workspace.Workspace
type WorkspacePage = workspace.WorkspacePage
type TeamMember = workspace.TeamMember
type TeamMembersPage = workspace.TeamMembersPage
type TeamInvitation = workspace.TeamInvitation
type TeamInvitationsPage = workspace.TeamInvitationsPage
type AdminWorkspaceSummary = workspace.AdminWorkspaceSummary
type AdminWorkspacePage = workspace.AdminWorkspacePage
type AdminWorkspaceMember = workspace.AdminWorkspaceMember

var _ workspace.Records = (*Store)(nil)
var _ workspace.Access = (*Store)(nil)
