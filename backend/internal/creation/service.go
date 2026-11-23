// Package creation owns project revisions and creative input state. Later
// workflow and billing models remain separate from this structural extraction.
package creation

import (
	"context"
	"errors"
	"regexp"
	"time"

	"dianying.local/backend/internal/identity"
)

type Service struct {
	transactions Transactions
	documents    DocumentTransactions
	now          func() time.Time
	inputs       *privateInputs
}

var ErrUnavailable = errors.New("creation unavailable")
var ErrRequestRegionMismatch = errors.New("storyboard region differs from the frozen request")
var ErrRequestRegionRequired = errors.New("frozen referenced request has no license region; resend required")

var projectID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func New(transactions Transactions, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{transactions: transactions, now: now}
}

func (s *Service) with(ctx context.Context, session identity.Session, wid string, fn func(StoryboardStore) error) error {
	if s == nil || s.transactions == nil {
		return ErrUnavailable
	}
	return s.transactions(ctx, session, wid, fn)
}
