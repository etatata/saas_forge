package payment

import "time"

type AttemptStatus string

const (
	AttemptPending     AttemptStatus = "pending"
	AttemptUnknown     AttemptStatus = "unknown"
	AttemptSucceeded   AttemptStatus = "succeeded"
	AttemptFailed      AttemptStatus = "failed"
	AttemptLateSuccess AttemptStatus = "late_success"
)

type Attempt struct {
	ID            string        `json:"id"`
	OrderID       string        `json:"orderId"`
	WorkspaceID   string        `json:"workspaceId"`
	Provider      string        `json:"provider"`
	RequestKey    string        `json:"requestKey"`
	Currency      Currency      `json:"currency"`
	AmountMinor   int64         `json:"amountMinor"`
	Status        AttemptStatus `json:"status"`
	ProviderTrade string        `json:"providerTradeId,omitempty"`
	CreatedAt     time.Time     `json:"createdAt"`
	UpdatedAt     time.Time     `json:"updatedAt"`
}
