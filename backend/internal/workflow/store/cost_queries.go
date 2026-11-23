package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type CostQueries struct{ tx *sql.Tx }

func NewCostQueries(tx *sql.Tx) *CostQueries { return &CostQueries{tx: tx} }
func (s *CostQueries) ReadBillingCostTasks(ctx context.Context, wid, unit string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT video_task_id::text FROM workflow_runs WHERE workspace_id=$1 AND billing_unit_id=$2 ORDER BY video_task_id::text LIMIT 10001`, wid, unit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if len(out) > 10000 {
		return nil, kernel.ErrConflict
	}
	return out, rows.Err()
}
func (s *CostQueries) ReadCostTargets(ctx context.Context, wid string, requested []workflow.CostTarget) ([]workflow.CostTarget, error) {
	raw, err := json.Marshal(requested)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT r.billing_unit_id::text,r.video_task_id::text FROM workflow_runs r JOIN jsonb_to_recordset($2::jsonb) AS wanted("UnitID" uuid,"TaskID" uuid) ON wanted."UnitID"=r.billing_unit_id AND wanted."TaskID"=r.video_task_id WHERE r.workspace_id=$1 ORDER BY r.billing_unit_id::text,r.video_task_id::text`, wid, raw)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []workflow.CostTarget{}
	for rows.Next() {
		var target workflow.CostTarget
		if err := rows.Scan(&target.UnitID, &target.TaskID); err != nil {
			return nil, err
		}
		out = append(out, target)
	}
	return out, rows.Err()
}

var _ workflow.CostTargetQueries = (*CostQueries)(nil)

// ReadCostReportRuns binds expenses to their precise execution and Credits to
// the original funded task. Platform repairs can reuse a unit without owning it.
func (s *CostQueries) ReadCostReportRuns(ctx context.Context, tasks []workflow.CostReportTask, asOf time.Time, limit int) ([]workflow.CostReportRun, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(tasks)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT r.workspace_id::text,r.video_task_id::text,r.id::text,r.billing_unit_id::text,r.funding_kind='quote'
		FROM jsonb_to_recordset($1::jsonb) AS selected("WorkspaceID" uuid,"TaskID" uuid)
		JOIN workflow_runs r ON r.workspace_id=selected."WorkspaceID" AND r.video_task_id=selected."TaskID"
		WHERE r.created_at<=$2 LIMIT $3`, raw, asOf.UTC().Truncate(time.Microsecond), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []workflow.CostReportRun
	for rows.Next() {
		var run workflow.CostReportRun
		if err := rows.Scan(&run.WorkspaceID, &run.TaskID, &run.RunID, &run.UnitID, &run.OwnsCredits); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, rows.Err()
}
