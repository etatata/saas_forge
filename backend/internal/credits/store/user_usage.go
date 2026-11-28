package store

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/credits"
)

type UsageReader struct {
	pool *pgxpool.Pool
}

func NewUsageReader(pool *pgxpool.Pool) *UsageReader {
	if pool == nil {
		return nil
	}
	return &UsageReader{pool: pool}
}

func (s *UsageReader) ReadCredits(ctx context.Context, _ string, workspaceID, cursor string, limit int) (credits.Usage, error) {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	return s.read(ctx, workspaceID, start, end, cursor, limit)
}

func (s *UsageReader) ReadCreditUsage(ctx context.Context, _ string, workspaceID, fromDate, beforeDate, cursor string, limit int) (credits.Usage, error) {
	start, err := time.Parse("2006-01-02", fromDate)
	if err != nil {
		return credits.Usage{}, err
	}
	end, err := time.Parse("2006-01-02", beforeDate)
	if err != nil {
		return credits.Usage{}, err
	}
	return s.read(ctx, workspaceID, start, end, cursor, limit)
}

func (s *UsageReader) read(ctx context.Context, workspaceID string, start, end time.Time, cursor string, limit int) (credits.Usage, error) {
	if s == nil || s.pool == nil {
		return credits.Usage{}, errors.New("credits repository is unavailable")
	}
	if limit < 1 || limit > 100 {
		return credits.Usage{}, errors.New("credits page limit is invalid")
	}
	var balance, reserved int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(balance, 0) FROM credit_accounts WHERE workspace_id = $1::uuid`, workspaceID).Scan(&balance)
	if errors.Is(err, pgx.ErrNoRows) {
		balance = 0
	} else if err != nil {
		return credits.Usage{}, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0) FROM credit_reservations WHERE workspace_id = $1::uuid AND status = 'reserved'`, workspaceID).Scan(&reserved); err != nil {
		return credits.Usage{}, err
	}
	readAt := time.Now().UTC()
	usage := credits.Usage{
		WorkspaceID: workspaceID,
		TimeZone:    "UTC",
		FromDate:    start.Format("2006-01-02"),
		BeforeDate:  end.Format("2006-01-02"),
		ReadAt:      readAt,
		Wallet: credits.Wallet{
			Available:      strconv.FormatInt(balance, 10),
			Reserved:       strconv.FormatInt(reserved, 10),
			RefundReserved: "0",
		},
		Items: make([]credits.LedgerItem, 0, limit),
	}
	var settled, returned, net int64
	if err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN amount < 0 THEN -amount ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN amount > 0 AND reason LIKE '%refund%' THEN amount ELSE 0 END), 0),
			COALESCE(SUM(amount), 0)
		FROM credit_ledger
		WHERE workspace_id = $1::uuid AND created_at >= $2 AND created_at < $3`, workspaceID, start, end).Scan(&settled, &returned, &net); err != nil {
		return credits.Usage{}, err
	}
	usage.Summary = credits.Summary{Settled: strconv.FormatInt(settled, 10), Returned: strconv.FormatInt(returned, 10), Net: strconv.FormatInt(net, 10)}

	query := `
		SELECT id::text, amount, reason, created_at
		FROM credit_ledger
		WHERE workspace_id = $1::uuid AND created_at >= $2 AND created_at < $3
		  AND ($4 = '' OR (created_at, id) < (
			SELECT created_at, id FROM credit_ledger WHERE workspace_id = $1::uuid AND id = $4::uuid
		  ))
		ORDER BY created_at DESC, id DESC
		LIMIT $5`
	rows, err := s.pool.Query(ctx, query, workspaceID, start, end, cursor, limit+1)
	if err != nil {
		return credits.Usage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, reason string
		var amount int64
		var postedAt time.Time
		if err := rows.Scan(&id, &amount, &reason, &postedAt); err != nil {
			return credits.Usage{}, err
		}
		if len(usage.Items) == limit {
			next := usage.Items[len(usage.Items)-1].ID
			usage.NextCursor = &next
			break
		}
		if amount < 0 {
			amount = -amount
		}
		usage.Items = append(usage.Items, credits.LedgerItem{ID: id, Kind: reason, Amount: strconv.FormatInt(amount, 10), PostedAt: postedAt.UTC()})
	}
	if err := rows.Err(); err != nil {
		return credits.Usage{}, err
	}
	return usage, nil
}

var _ credits.UsageReader = (*UsageReader)(nil)
