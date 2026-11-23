package identity

import (
	"context"
	"errors"
)

func (s *Service) IssueWorkspaceInvite(ctx context.Context, session Session, wid, email, role, key string) (RegistrationInvitation, error) {
	return s.WorkspaceService(session).IssueWorkspaceInvite(ctx, workspaceActor(session), wid, email, role, key)
}
func (s *Service) RevokeWorkspaceInvite(ctx context.Context, session Session, wid, id string) error {
	return s.WorkspaceService(session).RevokeWorkspaceInvite(ctx, workspaceActor(session), wid, id)
}
func (s *Service) AcceptWorkspaceInvite(ctx context.Context, session Session, token, key string) (WorkspaceEntry, error) {
	return s.WorkspaceService(session).AcceptWorkspaceInvite(ctx, workspaceActor(session), token, key)
}
func (s *Service) ListTeamInvitations(ctx context.Context, session Session, wid, cursor string, limit int) (TeamInvitationsPage, error) {
	return s.WorkspaceService(session).ListTeamInvitations(ctx, workspaceActor(session), wid, cursor, limit)
}
func (s *Service) PreviewWorkspaceInvite(ctx context.Context, token string) (WorkspaceInvitationPreview, error) {
	return s.WorkspaceService(Session{}).PreviewWorkspaceInvite(ctx, token)
}
func (s *Service) registrationInviteDeliverable(ctx context.Context, job MailJob) (bool, error) {
	r, err := s.cfg.Store.DeliverableInvitation(ctx, job.InvitationID, job.TokenDigest, s.cfg.Now())
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if r.Kind == "bootstrap" {
		return true, nil
	}
	return s.inviterAllows(ctx, s.cfg.Store, r.IssuerID, r.TargetWorkspaceID, r.Role)
}
