package workspacedata

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing/readmodel"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
	"errors"
	"time"
)

type Records struct {
	*workspacestore.Store
	q workspacestore.Queryer
}

func New(q workspacestore.Queryer) *Records { return &Records{Store: workspacestore.New(q), q: q} }
func (r *Records) ReadBalanceAndUsage(ctx context.Context, id string, since time.Time) (workspace.CreditsBalance, []workspace.UsageSummaryItem, error) {
	tx, ok := r.q.(*sql.Tx)
	if !ok {
		return workspace.CreditsBalance{}, nil, errors.New("workspace balance requires authorized transaction")
	}
	b, items, err := readmodel.Workspace(ctx, tx, id, since)
	usage := make([]workspace.UsageSummaryItem, 0, len(items))
	for _, item := range items {
		usage = append(usage, workspace.UsageSummaryItem{Kind: item.Kind, Entries: item.Entries, Amount: item.Amount})
	}
	return workspace.CreditsBalance{Available: b.Available, Reserved: b.Reserved, RefundReserved: b.RefundReserved}, usage, err
}
