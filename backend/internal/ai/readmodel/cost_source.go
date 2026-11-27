package aireadmodel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"saasforge.local/backend/internal/ai"
)

type CostQueries struct{ tx *sql.Tx }

func NewCostQueries(tx *sql.Tx) *CostQueries { return &CostQueries{tx: tx} }
func (s *CostQueries) ReadCostSource(ctx context.Context, wid, id string) (ai.CostSource, bool, error) {
	var source ai.CostSource
	err := s.tx.QueryRowContext(ctx, `SELECT a.workspace_id::text,a.id::text,a.billing_unit_id::text,a.provider,a.account_ref,a.region,a.provider_request_key::text,COALESCE(x.external_id,''),a.prepared_at FROM ai_attempts a LEFT JOIN ai_attempt_external_ids x ON x.workspace_id=a.workspace_id AND x.attempt_id=a.id WHERE a.workspace_id=$1 AND a.id=$2`, wid, id).Scan(&source.WorkspaceID, &source.AttemptID, &source.UnitID, &source.Provider, &source.AccountRef, &source.Region, &source.RequestKey, &source.ExternalID, &source.OccurredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return source, false, nil
	}
	return source, err == nil, err
}

var _ ai.CostSourceQueries = (*CostQueries)(nil)

func (s *CostQueries) AttemptModels(ctx context.Context, workspaceID string, ids []string) (map[string]string, error) {
	models := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return models, nil
	}
	input, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text,model FROM ai_attempts WHERE workspace_id=$1
		AND id IN (SELECT value::uuid FROM jsonb_array_elements_text($2::jsonb))`, workspaceID, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, model string
		if err := rows.Scan(&id, &model); err != nil {
			return nil, err
		}
		models[id] = model
	}
	return models, rows.Err()
}

func (s *CostQueries) ReadCostReportAttempts(ctx context.Context, runs []ai.CostReportRun, asOf time.Time, limit int) ([]ai.CostReportAttempt, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(runs)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT a.workspace_id::text,a.run_id::text,a.id::text
		FROM jsonb_to_recordset($1::jsonb) AS selected("WorkspaceID" uuid,"RunID" uuid)
		JOIN ai_attempts a ON a.workspace_id=selected."WorkspaceID" AND a.run_id=selected."RunID"
		WHERE a.prepared_at<=$2 LIMIT $3`, raw, asOf.UTC().Truncate(time.Microsecond), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ai.CostReportAttempt
	for rows.Next() {
		var attempt ai.CostReportAttempt
		if err := rows.Scan(&attempt.WorkspaceID, &attempt.RunID, &attempt.AttemptID); err != nil {
			return nil, err
		}
		result = append(result, attempt)
	}
	return result, rows.Err()
}
