package facts

import (
	"context"
	"saasforge.local/backend/internal/workspace"
	"time"
)

// WorkspaceData contains workspace-owned persistence capabilities only. Private
// identity credentials and authorization remain in the identity domain bridge.
type WorkspaceData interface {
	workspace.Records
	workspace.Access
	ListSpaces(context.Context, string, string, int) ([]workspace.Workspace, error)
	ListMembers(context.Context, string, string, string, int) ([]workspace.TeamMember, error)
	ListInvitations(context.Context, string, string, int) ([]workspace.TeamInvitation, []string, error)
	ListAdminSpaces(context.Context, string, bool, time.Time, string, int) ([]workspace.AdminWorkspaceSummary, error)
	AdminMembers(context.Context, string) ([]workspace.AdminMemberRecord, error)
	ReadBalanceAndUsage(context.Context, string, time.Time) (workspace.CreditsBalance, []workspace.UsageSummaryItem, error)
}
type WorkspaceStore interface {
	WorkspaceData() WorkspaceData
	SetDefaultWorkspace(context.Context, string, string, bool) error
	SwitchDefaultWorkspace(context.Context, string, string, *string) error
	LockRegistrationEmail(context.Context, string) error
}
