package workspace

import "time"

type Workspace struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Role           string `json:"role"`
	Revision       string `json:"revision"`
	CanConfirmFees bool   `json:"canConfirmFees"`
	MemberCount    int    `json:"memberCount"`
	Restricted     bool   `json:"restricted"`
}

type WorkspaceCreation struct {
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
}

type WorkspacePage struct {
	Items    []Workspace `json:"items"`
	PageInfo struct {
		NextCursor *string `json:"nextCursor"`
	} `json:"pageInfo"`
}

type TeamMember struct {
	UserID   string    `json:"userId"`
	Email    string    `json:"email"`
	Nickname string    `json:"nickname"`
	Role     string    `json:"role"`
	Revision string    `json:"revision"`
	JoinedAt time.Time `json:"joinedAt"`
}
type TeamInvitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expiresAt"`
}
type TeamMembersPage struct {
	Items    []TeamMember `json:"items"`
	PageInfo struct {
		NextCursor *string `json:"nextCursor"`
	} `json:"pageInfo"`
}
type TeamInvitationsPage struct {
	Items    []TeamInvitation `json:"items"`
	PageInfo struct {
		NextCursor *string `json:"nextCursor"`
	} `json:"pageInfo"`
}
type WorkspaceEntry struct {
	WorkspaceID string `json:"workspaceId"`
}
type WorkspaceInvitationPreview struct {
	WorkspaceID   string    `json:"workspaceId"`
	WorkspaceName string    `json:"workspaceName"`
	Email         string    `json:"email"`
	Role          string    `json:"role"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

type RegistrationInvitation struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
}
