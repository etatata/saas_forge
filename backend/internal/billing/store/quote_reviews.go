package billingstore

import (
	"context"
	"dianying.local/backend/internal/billing"
)

func (s *Store) ProjectQuoteRecords(ctx context.Context, wid, project string) ([]billing.QuoteReviewRecord, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text,workspace_id::text,business_key,quote_status,expires_at,scope,quote_snapshot,created_at FROM billing_units WHERE workspace_id=$1 AND quote_snapshot->>'projectRef'=$2 ORDER BY created_at DESC,id DESC LIMIT 10001`, wid, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []billing.QuoteReviewRecord{}
	for rows.Next() {
		var row billing.QuoteReviewRecord
		if err := rows.Scan(&row.ID, &row.WorkspaceID, &row.Key, &row.Status, &row.ExpiresAt, &row.Scope, &row.Snapshot, &row.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
		if len(out) > 10000 {
			return nil, billing.ErrUnavailable
		}
	}
	return out, rows.Err()
}
