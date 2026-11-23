package usage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

// Read reads the wallet, period totals and a bounded page in one MVCC
// snapshot. The time range is also part of cursor validation.
func Read(ctx context.Context, tx *sql.Tx, wid string, period billing.UsagePeriod, cursor string, limit int) (billing.UsagePage, error) {
	page := billing.UsagePage{WorkspaceID: wid, TimeZone: period.TimeZone, FromDate: period.FromDate, BeforeDate: period.BeforeDate}
	var raw []byte
	var cursorValid bool
	err := tx.QueryRowContext(ctx, `
WITH entries AS NOT MATERIALIZED (
  SELECT id, kind, amount, billing_unit_id, created_at
  FROM billing_ledger WHERE workspace_id=$1 AND created_at >= $2 AND created_at < $3
), cursor_entry AS (
  SELECT id, created_at FROM entries WHERE id=NULLIF($4,'')::uuid
), totals AS (
  SELECT COALESCE(sum(amount) FILTER (WHERE kind='generation_settle'),0) AS settled,
         COALESCE(sum(amount) FILTER (WHERE kind='generation_refund' AND billing_unit_id IS NOT NULL),0) AS returned
  FROM entries
), tasks AS (
  SELECT count(DISTINCT t.video_task_id) AS count
  FROM (SELECT DISTINCT billing_unit_id FROM entries WHERE kind='generation_settle') u
  JOIN workflow_cost_target_facts t ON t.workspace_id=$1 AND t.billing_unit_id=u.billing_unit_id
), page_entries AS (
  SELECT e.id, e.kind, e.amount, e.created_at
  FROM entries e
  WHERE $4='' OR (e.created_at,e.id)<(SELECT created_at,id FROM cursor_entry)
  ORDER BY e.created_at DESC,e.id DESC LIMIT $5
)
SELECT statement_timestamp(), COALESCE(w.available,0)::text, COALESCE(w.reserved,0)::text,
  COALESCE(w.refund_reserved,0)::text, s.settled::text, s.returned::text, (s.settled-s.returned)::text, t.count,
  $4='' OR EXISTS(SELECT 1 FROM cursor_entry),
  COALESCE((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
    'id', e.id, 'kind', e.kind, 'amount', e.amount::text,
    'postedAt', to_char(e.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),
    'originalEntryId', original.id, 'originalAmount', original.amount::text,
    'originalPostedAt', to_char(original.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"')
  )) ORDER BY e.created_at DESC,e.id DESC)
  FROM page_entries e
  LEFT JOIN LATERAL (
    SELECT o.id, o.amount, o.created_at
    FROM billing_consumption_returns r
    JOIN billing_ledger o ON o.workspace_id=r.workspace_id AND o.id=r.original_ledger_id
    WHERE r.workspace_id=$1 AND r.refund_ledger_id=e.id
    LIMIT 1
  ) original ON e.kind='generation_refund'),'[]'::jsonb)
FROM totals s CROSS JOIN tasks t LEFT JOIN billing_wallets w ON w.workspace_id=$1`,
		wid, period.From, period.Before, strings.ToLower(cursor), limit+1).Scan(
		&page.ReadAt, &page.Wallet.Available, &page.Wallet.Reserved, &page.Wallet.RefundReserved,
		&page.Summary.Settled, &page.Summary.Returned, &page.Summary.Net, &page.Summary.TaskCount, &cursorValid, &raw,
	)
	if err != nil {
		return billing.UsagePage{}, err
	}
	if !cursorValid {
		return billing.UsagePage{}, kernel.ErrInvalid
	}
	if err := json.Unmarshal(raw, &page.Items); err != nil {
		return billing.UsagePage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.NextCursor = page.Items[limit-1].ID
	}
	page.ReadAt = page.ReadAt.UTC()
	return page, nil
}
