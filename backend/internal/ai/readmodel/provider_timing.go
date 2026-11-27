package aireadmodel

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"saasforge.local/backend/internal/ai"
)

type ProviderTimingQueries struct{ tx *sql.Tx }

func NewProviderTimingQueries(tx *sql.Tx) *ProviderTimingQueries {
	return &ProviderTimingQueries{tx: tx}
}

func (q *ProviderTimingQueries) ReadProviderTiming(ctx context.Context, runs []ai.CostReportRun, asOf time.Time, limit int) ([]ai.ProviderTimingFact, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(runs)
	if err != nil {
		return nil, err
	}
	rows, err := q.tx.QueryContext(ctx, `WITH selected AS MATERIALIZED (
 SELECT a.workspace_id,a.run_id,a.job_id,a.id
 FROM jsonb_to_recordset($1::jsonb) AS r("WorkspaceID" uuid,"RunID" uuid)
 JOIN ai_attempts a ON a.workspace_id=r."WorkspaceID" AND a.run_id=r."RunID"
 ), facts AS (
 SELECT a.workspace_id,a.run_id,a.job_id,a.id AS attempt_id,0 AS stream,s.sequence,
  COALESCE(s.recorded_at,s.observed_at) AS at,'' AS direction,'' AS transport_state,s.state AS submission_state,
  NULL::timestamptz AS started_at,NULL::timestamptz AS finished_at,'' AS wait_state,'' AS call_id
 FROM selected a JOIN ai_submission_observations s ON s.workspace_id=a.workspace_id AND s.attempt_id=a.id
 WHERE COALESCE(s.recorded_at,s.observed_at)<=$2
 UNION ALL
 SELECT a.workspace_id,a.run_id,a.job_id,a.id,1,e.sequence,
  COALESCE(e.recorded_at,e.observed_at),e.direction,e.transport_state,'',
  e.transport_started_at,e.transport_finished_at,e.provider_wait_state,COALESCE(e.transport_call_id::text,'')
 FROM selected a JOIN ai_attempt_evidence e ON e.workspace_id=a.workspace_id AND e.attempt_id=a.id
 WHERE (e.direction IN ('response','poll','retrieval') OR (e.direction='request' AND e.transport_call_id IS NOT NULL AND e.transport_state='prepared'))
 AND COALESCE(e.recorded_at,e.observed_at)<=$2
 AND (e.transport_state<>'prepared' OR COALESCE((
  SELECT bool_or(c.state='complete') FROM ai_evidence_captures c WHERE c.workspace_id=e.workspace_id AND c.attempt_id=e.attempt_id AND c.evidence_id=e.id
 ),true))
 )
 SELECT workspace_id::text,run_id::text,job_id::text,attempt_id::text,at,direction,transport_state,submission_state,started_at,finished_at,wait_state,call_id
 FROM facts ORDER BY workspace_id,run_id,job_id,attempt_id,stream,sequence LIMIT $3`, raw, asOf.UTC().Truncate(time.Microsecond), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var facts []ai.ProviderTimingFact
	for rows.Next() {
		var fact ai.ProviderTimingFact
		var from, before sql.NullTime
		if err := rows.Scan(&fact.WorkspaceID, &fact.RunID, &fact.JobID, &fact.AttemptID, &fact.RecordedAt, &fact.Direction,
			&fact.TransportState, &fact.SubmissionState, &from, &before, &fact.Timing.AsyncState, &fact.CallID); err != nil {
			return nil, err
		}
		fact.RecordedAt = fact.RecordedAt.UTC()
		if from.Valid && before.Valid {
			fact.Timing.From, fact.Timing.Before = from.Time.UTC(), before.Time.UTC()
		}
		facts = append(facts, fact)
	}
	return facts, rows.Err()
}
