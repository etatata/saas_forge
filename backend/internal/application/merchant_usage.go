package application

import (
	"context"
	"database/sql"
	"regexp"
	"time"

	"dianying.local/backend/internal/billing"
	usagequeries "dianying.local/backend/internal/billing/readmodel/usage"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

var usageCursor = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type merchantUsageTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}

type MerchantUsage struct {
	transactions merchantUsageTransactions
	now          kernel.Clock
}

func NewMerchantUsage(transactions merchantUsageTransactions, now kernel.Clock) *MerchantUsage {
	if now == nil {
		now = time.Now
	}
	return &MerchantUsage{transactions: transactions, now: now}
}

func (s *MerchantUsage) Read(ctx context.Context, session identity.Session, wid, fromDate, beforeDate, cursor string, limit int) (billing.UsagePage, error) {
	if s == nil || s.transactions == nil {
		return billing.UsagePage{}, billing.ErrUnavailable
	}
	if limit < 1 || limit > 100 || (cursor != "" && !usageCursor.MatchString(cursor)) {
		return billing.UsagePage{}, kernel.ErrInvalid
	}
	period, err := billing.NewUsagePeriod(s.now(), billing.WorkspaceUsageTimeZone, fromDate, beforeDate)
	if err != nil {
		return billing.UsagePage{}, err
	}
	var page billing.UsagePage
	err = s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		page, err = usagequeries.Read(ctx, tx, wid, period, cursor, limit)
		return err
	})
	return page, err
}
