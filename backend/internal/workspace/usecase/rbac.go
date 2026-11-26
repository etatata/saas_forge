package usecase

import perms "saasforge.local/backend/internal/workspace/permissions"

type Role = perms.Role

const (
	Owner  = perms.Owner
	Admin  = perms.Admin
	Member = perms.Member
	Viewer = perms.Viewer
)

type WorkspaceMember struct {
	UserID, WorkspaceID string
	Role                Role
}

func Can(member WorkspaceMember, permission string) bool {
	return perms.Allows(member.Role, permission)
}

func Authorize(member WorkspaceMember, resourceWorkspaceID, permission string) bool {
	return member.WorkspaceID != "" && member.WorkspaceID == resourceWorkspaceID && Can(member, permission)
}
