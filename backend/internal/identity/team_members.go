package identity

import "context"

func (s *Service) ListTeamMembers(ctx context.Context, session Session, wid, search, cursor string, limit int) (TeamMembersPage, error) {
	return s.WorkspaceService(session).ListTeamMembers(ctx, workspaceActor(session), wid, search, cursor, limit)
}
func (s *Service) UpdateWorkspaceMember(ctx context.Context, session Session, wid, target, role, revision string) (TeamMember, error) {
	return s.WorkspaceService(session).UpdateWorkspaceMember(ctx, workspaceActor(session), wid, target, role, revision)
}
func (s *Service) RemoveWorkspaceMember(ctx context.Context, session Session, wid, target, revision string) error {
	return s.WorkspaceService(session).RemoveWorkspaceMember(ctx, workspaceActor(session), wid, target, revision)
}
