package identity

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
)

type Workspace = workspace.Workspace
type WorkspaceCreation = workspace.WorkspaceCreation
type WorkspacePage = workspace.WorkspacePage

func (s *Service) createDefaultWorkspaceTx(ctx context.Context, tx Store, uid string) (Workspace, error) {
	return s.WorkspaceService(Session{}).CreateDefaultTx(ctx, s.workspaceBoundary(Session{}, tx), uid)
}
func workspaceActor(session Session) kernel.Actor {
	return kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID}
}
