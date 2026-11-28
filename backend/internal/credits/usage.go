package credits

import (
	"context"
	"time"
)

type Wallet struct {
	Available      string `json:"available"`
	Reserved       string `json:"reserved"`
	RefundReserved string `json:"refundReserved"`
}

type Summary struct {
	Settled   string `json:"settled"`
	Returned  string `json:"returned"`
	Net       string `json:"net"`
	TaskCount int    `json:"taskCount"`
}

type LedgerItem struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Amount           string     `json:"amount"`
	PostedAt         time.Time  `json:"postedAt"`
	OriginalEntryID  string     `json:"originalEntryId,omitempty"`
	OriginalAmount   string     `json:"originalAmount,omitempty"`
	OriginalPostedAt *time.Time `json:"originalPostedAt,omitempty"`
}

type Usage struct {
	WorkspaceID string       `json:"workspaceId"`
	TimeZone    string       `json:"timeZone"`
	FromDate    string       `json:"fromDate"`
	BeforeDate  string       `json:"beforeDate"`
	ReadAt      time.Time    `json:"readAt"`
	Wallet      Wallet       `json:"wallet"`
	Summary     Summary      `json:"summary"`
	Items       []LedgerItem `json:"items"`
	NextCursor  *string      `json:"nextCursor"`
}

type UsageReader interface {
	ReadCreditUsage(context.Context, string, string, string, string, string, int) (Usage, error)
	ReadCredits(context.Context, string, string, string, int) (Usage, error)
}
