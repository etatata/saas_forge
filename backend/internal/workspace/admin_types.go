package workspace

import "time"

type ConsolePageInfo struct {
	NextCursor *string `json:"nextCursor"`
}
type WorkspaceRestriction struct {
	RestrictedAt time.Time `json:"restrictedAt"`
	Reason       string    `json:"reason"`
	RestrictedBy string    `json:"restrictedBy"`
}
type AdminWorkspaceSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	CreatedAt   time.Time `json:"createdAt"`
	MemberCount int       `json:"memberCount"`
	Restricted  bool      `json:"restricted"`
}
type AdminWorkspacePage struct {
	Items    []AdminWorkspaceSummary `json:"items"`
	PageInfo ConsolePageInfo         `json:"pageInfo"`
}
type AdminWorkspaceMember struct {
	UserID      string    `json:"userId"`
	MaskedEmail string    `json:"maskedEmail"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	JoinedAt    time.Time `json:"joinedAt"`
}
type CreditsBalance struct {
	Available      string `json:"available"`
	Reserved       string `json:"reserved"`
	RefundReserved string `json:"refundReserved"`
}
type UsageSummaryItem struct {
	Kind    string `json:"kind"`
	Entries int    `json:"entries"`
	Amount  string `json:"amount"`
}
type AdminWorkspaceDetail struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	CreatedAt   time.Time              `json:"createdAt"`
	MemberCount int                    `json:"memberCount"`
	Restriction *WorkspaceRestriction  `json:"restriction"`
	Members     []AdminWorkspaceMember `json:"members"`
	Wallet      CreditsBalance         `json:"wallet"`
	UsageSince  time.Time              `json:"usageSince"`
	Usage       []UsageSummaryItem     `json:"usage"`
}

// AdminMemberRecord carries unmasked source facts; presentation masking is domain policy.
type AdminMemberRecord struct {
	AdminWorkspaceMember
	Email string
}
