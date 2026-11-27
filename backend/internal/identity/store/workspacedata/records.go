package workspacedata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"saasforge.local/backend/internal/workspace"
	workspacestore "saasforge.local/backend/internal/workspace/store"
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

	var balance int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(balance, 0)
		FROM credit_accounts
		WHERE workspace_id = $1::uuid`, id).Scan(&balance); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return workspace.CreditsBalance{}, nil, err
	}

	var reserved int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)
		FROM credit_reservations
		WHERE workspace_id = $1::uuid AND status = 'reserved'`, id).Scan(&reserved); err != nil {
		return workspace.CreditsBalance{}, nil, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT reason, COUNT(*)::int, COALESCE(SUM(amount), 0)
		FROM credit_ledger
		WHERE workspace_id = $1::uuid AND created_at >= $2
		GROUP BY reason
		ORDER BY reason`, id, since)
	if err != nil {
		return workspace.CreditsBalance{}, nil, err
	}
	defer rows.Close()

	usage := make([]workspace.UsageSummaryItem, 0)
	for rows.Next() {
		var kind string
		var entries int
		var amount int64
		if err := rows.Scan(&kind, &entries, &amount); err != nil {
			return workspace.CreditsBalance{}, nil, err
		}
		usage = append(usage, workspace.UsageSummaryItem{
			Kind:    kind,
			Entries: entries,
			Amount:  fmt.Sprintf("%d", amount),
		})
	}
	if err := rows.Err(); err != nil {
		return workspace.CreditsBalance{}, nil, err
	}
	return workspace.CreditsBalance{
		Available:      fmt.Sprintf("%d", balance),
		Reserved:       fmt.Sprintf("%d", reserved),
		RefundReserved: "0",
	}, usage, nil
}
