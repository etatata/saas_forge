package platformruntime

import (
	"context"

	"saasforge.local/backend/internal/credits"
	userapi "saasforge.local/backend/internal/httpapi/user"
)

type userCreditUsageAdapter struct {
	reader credits.UsageReader
}

func (a userCreditUsageAdapter) ReadCreditUsage(ctx context.Context, userID, workspaceID, fromDate, beforeDate, cursor string, limit int) (userapi.CreditUsage, error) {
	usage, err := a.reader.ReadCreditUsage(ctx, userID, workspaceID, fromDate, beforeDate, cursor, limit)
	return convertCreditUsage(usage), err
}

func (a userCreditUsageAdapter) ReadCredits(ctx context.Context, userID, workspaceID, cursor string, limit int) (userapi.CreditUsage, error) {
	usage, err := a.reader.ReadCredits(ctx, userID, workspaceID, cursor, limit)
	return convertCreditUsage(usage), err
}

func convertCreditUsage(value credits.Usage) userapi.CreditUsage {
	items := make([]userapi.CreditLedgerItem, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, userapi.CreditLedgerItem{
			ID: item.ID, Kind: item.Kind, Amount: item.Amount, PostedAt: item.PostedAt,
			OriginalEntryID: item.OriginalEntryID, OriginalAmount: item.OriginalAmount, OriginalPostedAt: item.OriginalPostedAt,
		})
	}
	return userapi.CreditUsage{
		WorkspaceID: value.WorkspaceID, TimeZone: value.TimeZone, FromDate: value.FromDate, BeforeDate: value.BeforeDate,
		ReadAt:  value.ReadAt,
		Wallet:  userapi.CreditWallet{Available: value.Wallet.Available, Reserved: value.Wallet.Reserved, RefundReserved: value.Wallet.RefundReserved},
		Summary: userapi.CreditSummary{Settled: value.Summary.Settled, Returned: value.Summary.Returned, Net: value.Summary.Net, TaskCount: value.Summary.TaskCount},
		Items:   items, NextCursor: value.NextCursor,
	}
}
