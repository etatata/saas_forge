package costs

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

type CostQueries struct{ tx *sql.Tx }

func NewCostQueries(tx *sql.Tx) *CostQueries { return &CostQueries{tx: tx} }

func (q *CostQueries) ReadExpenseIdentity(ctx context.Context, workspaceID, eventID string) (billing.CostOrigin, error) {
	var origin billing.CostOrigin
	err := q.tx.QueryRowContext(ctx, `SELECT workspace_id::text,source_kind,source_id::text,provider
		FROM billing_cost_events WHERE workspace_id=$1 AND id=$2`, workspaceID, eventID).
		Scan(&origin.WorkspaceID, &origin.SourceKind, &origin.SourceID, &origin.Provider)
	if err == sql.ErrNoRows {
		return billing.CostOrigin{}, kernel.ErrNotFound
	}
	return origin, err
}

func (q *CostQueries) ReadCostRows(ctx context.Context, wid string, from, to time.Time, limit int) ([]billing.CostReportRow, time.Time, error) {
	rows, _, at, err := q.readCostRows(ctx, currentCosts+currentCostLinks+costRows, wid, from, to, limit)
	return rows, at, err
}

const currentCosts = `WITH eligible AS MATERIALIZED (
 SELECT * FROM billing_cost_events WHERE workspace_id=$1 AND occurred_at>=$2 AND occurred_at<$3 ORDER BY occurred_at,id LIMIT $4
 ), data AS MATERIALIZED (
 SELECT e.workspace_id,e.id,e.occurred_at,e.document AS event_document,r.document AS receipt_document,a.document AS allocation_document,est.document AS estimate_document,
 COALESCE((SELECT x.revision FROM billing_cost_revisions x WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.kind='adjustment' ORDER BY x.revision DESC LIMIT 1),0) AS last_adjustment_revision
 FROM eligible e JOIN billing_cost_heads h ON h.workspace_id=e.workspace_id AND h.event_id=e.id
 JOIN billing_cost_revisions r ON r.workspace_id=h.workspace_id AND r.event_id=h.event_id AND r.id=h.receipt_id
 LEFT JOIN billing_cost_allocation_heads ah ON ah.workspace_id=e.workspace_id AND ah.event_id=e.id
 LEFT JOIN billing_cost_allocations a ON a.workspace_id=ah.workspace_id AND a.event_id=ah.event_id AND a.id=ah.receipt_id
 LEFT JOIN LATERAL (SELECT x.document FROM billing_cost_revisions x WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.estimated_amount IS NOT NULL ORDER BY x.revision DESC LIMIT 1) est ON true
 )`

func (q *CostQueries) ReadTaskCostRows(ctx context.Context, scopes []billing.TaskCostScope, asOf time.Time, limit int) ([]billing.CostReportRow, []billing.CostLedger, time.Time, error) {
	selection, err := json.Marshal(scopes)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	return q.readCostRows(ctx, taskCostsAtCutoff+costDataAtCutoff+taskCostLinks+costRows, selection, asOf, limit)
}

func (q *CostQueries) ReadCostPeriod(ctx context.Context, wid string, windows []billing.CostPeriodWindow, asOf time.Time, limit int) ([]billing.CostReportRow, time.Time, error) {
	selection, err := json.Marshal(windows)
	if err != nil {
		return nil, time.Time{}, err
	}
	rows, _, at, err := q.readCostRows(ctx, costPeriodAtCutoff+costDataAtCutoff+periodCostLinks+costRows, selection, asOf, limit, wid)
	return rows, at, err
}

const costPeriodAtCutoff = `WITH period AS MATERIALIZED (
 SELECT "From" AS lo,"Before" AS hi FROM jsonb_to_recordset($1::jsonb) AS windows("From" timestamptz,"Before" timestamptz)
 ), eligible AS MATERIALIZED (
 SELECT e.workspace_id,e.id,e.occurred_at,e.document AS event_document,a.document AS allocation_document
 FROM billing_cost_events e LEFT JOIN LATERAL (
   SELECT x.document FROM billing_cost_allocations x
   WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.recorded_at<=$2
   ORDER BY x.version DESC LIMIT 1
 ) a ON true
 WHERE e.workspace_id=$4 AND e.created_at<=$2 AND e.occurred_at<=$2
 AND e.occurred_at >= (SELECT min(lo) FROM period) AND e.occurred_at < (SELECT max(hi) FROM period)
 AND EXISTS(SELECT 1 FROM period WHERE e.occurred_at>=lo AND e.occurred_at<hi)
 ORDER BY e.occurred_at,e.id LIMIT $3
 )`

// Expenses belong to a selected task's original unit or to the latest visible
// allocation's participants. Preserve an allocation invalidated by a cost
// adjustment so billing can identify its evidence and mark it stale.
const taskCostsAtCutoff = `WITH scope AS MATERIALIZED (
 SELECT "WorkspaceID" AS workspace_id,COALESCE("TaskIDs",'{}') AS tasks,COALESCE("UnitIDs",'{}') AS units,COALESCE("AttemptIDs",'{}') AS attempts
 FROM jsonb_to_recordset(COALESCE(NULLIF($1::jsonb,'null'::jsonb),'[]'::jsonb)) AS selected("WorkspaceID" uuid,"TaskIDs" uuid[],"UnitIDs" uuid[],"AttemptIDs" uuid[])
 ), candidates AS MATERIALIZED (
 SELECT s.workspace_id,e.id FROM scope s JOIN billing_cost_events e ON e.workspace_id=s.workspace_id AND e.unit_id=ANY(s.units)
 WHERE e.source_kind<>'ai' AND e.created_at<=$2 AND e.occurred_at<=$2
 UNION
 SELECT s.workspace_id,e.id FROM scope s JOIN billing_cost_events e ON e.workspace_id=s.workspace_id AND e.source_id=ANY(s.attempts)
 WHERE e.source_kind='ai' AND e.created_at<=$2 AND e.occurred_at<=$2
 UNION
 SELECT s.workspace_id,sh.event_id FROM scope s
 JOIN billing_cost_allocation_shares sh ON sh.workspace_id=s.workspace_id AND sh.task_id=ANY(s.tasks)
 JOIN billing_cost_allocations a ON a.workspace_id=sh.workspace_id AND a.event_id=sh.event_id AND a.id=sh.allocation_id
 WHERE a.recorded_at<=$2
 ), eligible AS MATERIALIZED (
 SELECT e.workspace_id,e.id,e.occurred_at,e.document AS event_document,a.document AS allocation_document
 FROM candidates c JOIN billing_cost_events e ON e.workspace_id=c.workspace_id AND e.id=c.id
 JOIN scope s ON s.workspace_id=c.workspace_id
 LEFT JOIN LATERAL (
   SELECT x.id,x.document FROM billing_cost_allocations x
   WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.recorded_at<=$2
   ORDER BY x.version DESC LIMIT 1
 ) a ON true
 WHERE e.created_at<=$2 AND e.occurred_at<=$2
 AND ((e.source_kind<>'ai' AND e.unit_id=ANY(s.units)) OR (e.source_kind='ai' AND e.source_id=ANY(s.attempts)) OR EXISTS (
   SELECT 1 FROM billing_cost_allocation_shares sh
   WHERE sh.workspace_id=e.workspace_id AND sh.event_id=e.id AND sh.allocation_id=a.id AND sh.task_id=ANY(s.tasks)
 ))
 ORDER BY e.occurred_at,e.id LIMIT $3
 )`

const costDataAtCutoff = `, data AS MATERIALIZED (
 SELECT e.workspace_id,e.id,e.occurred_at,e.event_document,r.document AS receipt_document,e.allocation_document,est.document AS estimate_document,
 COALESCE((SELECT x.revision FROM billing_cost_revisions x WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.kind='adjustment' AND x.recorded_at<=$2 ORDER BY x.revision DESC LIMIT 1),0) AS last_adjustment_revision
 FROM eligible e JOIN LATERAL (
   SELECT x.document FROM billing_cost_revisions x
   WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.recorded_at<=$2 ORDER BY x.revision DESC LIMIT 1
 ) r ON true
 LEFT JOIN LATERAL (
   SELECT x.document FROM billing_cost_revisions x
   WHERE x.workspace_id=e.workspace_id AND x.event_id=e.id AND x.estimated_amount IS NOT NULL AND x.recorded_at<=$2 ORDER BY x.revision DESC LIMIT 1
 ) est ON true
 )`

const currentCostLinks = `, linked AS MATERIALIZED (
 SELECT e.id AS event_id,l.id,l.workspace_id,l.billing_unit_id,l.kind,l.amount
 FROM data e
 JOIN billing_cost_unit_links x ON x.workspace_id=e.workspace_id AND x.event_id=e.id
 JOIN billing_ledger l ON l.workspace_id=x.workspace_id AND l.id=x.ledger_id AND l.billing_unit_id=x.unit_id
 LIMIT 10001
 )`

// An allocation change can alter expense membership without changing a
// selected unit's immutable ledger links.
const taskCostLinks = `, linked AS MATERIALIZED (
 SELECT x.event_id,l.id,l.workspace_id,l.billing_unit_id,l.kind,l.amount
 FROM scope s JOIN billing_cost_unit_links x ON x.workspace_id=s.workspace_id AND x.unit_id=ANY(s.units)
 JOIN billing_ledger l ON l.workspace_id=x.workspace_id AND l.id=x.ledger_id AND l.billing_unit_id=x.unit_id
 WHERE x.linked_at<=$2 AND l.created_at<=$2
 LIMIT 10001
 )`

const periodCostLinks = `, linked AS MATERIALIZED (
 SELECT e.id AS event_id,l.id,l.workspace_id,l.billing_unit_id,l.kind,l.amount
 FROM data e JOIN billing_cost_unit_links x ON x.workspace_id=e.workspace_id AND x.event_id=e.id
 JOIN billing_ledger l ON l.workspace_id=x.workspace_id AND l.id=x.ledger_id AND l.billing_unit_id=x.unit_id
 WHERE x.linked_at<=$2 AND l.created_at<=$2
 LIMIT 10001
 )`

const costRows = `, budget AS (
 SELECT (SELECT count(*) FROM linked)+COALESCE((SELECT sum(jsonb_array_length(NULLIF(allocation_document->'Shares','null'::jsonb))) FROM data),0)>10000 AS exceeded
 ), postings AS MATERIALIZED (
 SELECT event_id,id,jsonb_build_object('ID',id::text,'WorkspaceID',workspace_id::text,'UnitID',billing_unit_id::text,'Kind',kind,'Amount',amount) AS document
 FROM linked
 ), ledger_data AS (
 SELECT event_id,jsonb_agg(document ORDER BY id) AS document FROM postings GROUP BY event_id
 )
 SELECT statement_timestamp(),exceeded,CASE WHEN exceeded THEN '[]'::jsonb ELSE COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'Event',e.event_document,'Receipt',e.receipt_document,'EstimateReceipt',e.estimate_document,'Allocation',e.allocation_document,'LastAdjustmentRevision',e.last_adjustment_revision,
 'Ledgers',COALESCE(l.document,'[]'::jsonb)
 ) ORDER BY e.occurred_at,e.id) FROM data e LEFT JOIN ledger_data l ON l.event_id=e.id),'[]'::jsonb) END,
 CASE WHEN exceeded THEN '[]'::jsonb ELSE COALESCE((SELECT jsonb_agg(DISTINCT p.document) FROM postings p
 WHERE NOT EXISTS(SELECT 1 FROM data e WHERE e.id=p.event_id)),'[]'::jsonb) END
 FROM budget`

func (q *CostQueries) readCostRows(ctx context.Context, query string, args ...any) ([]billing.CostReportRow, []billing.CostLedger, time.Time, error) {
	var at time.Time
	var raw, rawLedger []byte
	var overBudget bool
	if err := q.tx.QueryRowContext(ctx, query, args...).Scan(&at, &overBudget, &raw, &rawLedger); err != nil {
		return nil, nil, at, err
	}
	if overBudget {
		return nil, nil, at, billing.ErrCostReportLimit
	}
	var rows []billing.CostReportRow
	var additional []billing.CostLedger
	if json.Unmarshal(raw, &rows) != nil || json.Unmarshal(rawLedger, &additional) != nil {
		return nil, nil, at, kernel.ErrConflict
	}
	return rows, additional, at, nil
}

var _ billing.CostReportQueries = (*CostQueries)(nil)
var _ billing.TaskCostReportQueries = (*CostQueries)(nil)
var _ billing.CostPeriodQueries = (*CostQueries)(nil)
