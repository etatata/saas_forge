package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/workflow"
)

type TimingQueries struct{ tx *sql.Tx }

func NewTimingQueries(tx *sql.Tx) *TimingQueries { return &TimingQueries{tx: tx} }

// ReadJobTiming reads workflow-owned scheduling facts without consulting the
// current lease. limit bounds observation rows, including legacy jobs.
func (q *TimingQueries) ReadJobTiming(ctx context.Context, runs []workflow.ReportRunKey, asOf time.Time, limit int) ([]workflow.JobTimingFact, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(runs)
	if err != nil {
		return nil, err
	}
	rows, err := q.tx.QueryContext(ctx, `WITH runs AS (
		SELECT DISTINCT "WorkspaceID" AS workspace_id,"RunID" AS run_id
		FROM jsonb_to_recordset($1::jsonb) AS selected("WorkspaceID" uuid,"RunID" uuid)
	)
	SELECT j.workspace_id::text,j.run_id::text,j.job_id::text,j.created_at,j.root_job_id::text,j.cycle,
		COALESCE(e.kind,''),COALESCE(e.revision,0),
		COALESCE(e.fence,0),e.recorded_at,e.ready_at,e.lease_until
	FROM runs r JOIN workflow_task_job_sources j ON j.workspace_id=r.workspace_id AND j.run_id=r.run_id
	LEFT JOIN workflow_job_timing_events registered ON registered.workspace_id=j.workspace_id AND registered.job_id=j.job_id AND registered.kind='registered'
	LEFT JOIN workflow_job_timing_events e ON e.workspace_id=j.workspace_id AND e.job_id=j.job_id AND e.recorded_at<=$2
	WHERE j.created_at<=$2 AND (registered.recorded_at IS NULL OR registered.recorded_at<=$2)
	ORDER BY j.workspace_id,j.run_id,j.job_id,e.revision
	LIMIT $3`, raw, asOf.UTC().Truncate(time.Microsecond), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []workflow.JobTimingFact
	for rows.Next() {
		var fact workflow.JobTimingFact
		var at, ready, lease sql.NullTime
		if err := rows.Scan(&fact.WorkspaceID, &fact.RunID, &fact.JobID, &fact.JobCreatedAt, &fact.Scope.RootJobID, &fact.Scope.Cycle,
			&fact.Kind, &fact.Revision, &fact.Fence, &at, &ready, &lease); err != nil {
			return nil, err
		}
		fact.Scope.WorkspaceID = fact.WorkspaceID
		if at.Valid {
			fact.At = at.Time.UTC()
		}
		if ready.Valid {
			value := ready.Time.UTC()
			fact.ReadyAt = &value
		}
		if lease.Valid {
			value := lease.Time.UTC()
			fact.LeaseUntil = &value
		}
		out = append(out, fact)
	}
	return out, rows.Err()
}
