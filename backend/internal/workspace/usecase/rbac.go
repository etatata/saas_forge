package usecase

type Role string

const (
	Owner  Role = "owner"
	Admin  Role = "admin"
	Member Role = "member"
	Viewer Role = "viewer"
)

type WorkspaceMember struct {
	UserID, WorkspaceID string
	Role                Role
}

func Can(member WorkspaceMember, permission string) bool {
	if member.Role == Owner {
		return true
	}
	if member.Role == Admin {
		return permission != "workspace.delete"
	}
	if member.Role == Member {
		return permission == "workspace.read" || permission == "ai.run"
	}
	return permission == "workspace.read"
}

func Authorize(member WorkspaceMember, resourceWorkspaceID, permission string) bool {
	return member.WorkspaceID != "" && member.WorkspaceID == resourceWorkspaceID && Can(member, permission)
}
