package facts

import (
	"context"
	"time"
)

// QuoteReview exposes safe scope identities, never private request bodies or prices.
type QuoteReview struct {
	Status string             `json:"status"`
	Scopes []QuoteReviewScope `json:"scopes"`
}
type QuoteReviewScope struct {
	RequestID       string   `json:"requestId"`
	VideoTaskID     string   `json:"videoTaskId"`
	Stage           string   `json:"stage"`
	Kind            string   `json:"kind"`
	QuoteID         string   `json:"quoteId"`
	ProjectRevision string   `json:"projectRevision"`
	Reasons         []string `json:"reasons"`
}

// Implementations are bound by application to the caller's authorized transaction.
type QuoteReviewReader interface {
	ReviewProjectQuotes(context.Context, string, string, int64, time.Time) (QuoteReview, error)
}
