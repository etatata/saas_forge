package creationreadmodel

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

type taskReader struct{ tx *sql.Tx }

func TaskQueries(tx *sql.Tx) creation.TaskQueries { return &taskReader{tx: tx} }
func (r *taskReader) ListTasks(ctx context.Context, in creation.TaskListQuery) (creation.TaskListResult, error) {
	if in.Limit < 1 || in.Limit > 101 || (in.IncludeBatchParents && in.WorkspaceID == "") || !in.Filters.Valid() {
		return creation.TaskListResult{}, kernel.ErrInvalid
	}
	query := `WITH page AS (
 SELECT t.id,t.workspace_id AS workspaceid,t.project_id AS projectid,t.request_id AS requestid,
  t.parent_task_id AS parenttaskid,t.variant_key AS variantkey,t.kind,r.skill_version_id AS skillversionid,
  r.workflow_type AS workflowtype,t.status,t.created_at AS createdat,t.updated_at AS updatedat,
  r.created_by AS actorid,t.execution_scope_id,t.outcome_revision
 FROM creation_video_tasks t JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE true`
	var args []any
	if !in.IncludeBatchParents {
		query += ` AND t.kind IN ('single','variant')`
	}
	if in.WorkspaceID != "" {
		query += ` AND t.workspace_id=` + bindTaskArg(&args, in.WorkspaceID)
	}
	query += taskWindowPredicate(in.Windows, &args)
	query += taskFilterPredicate(in.Filters, "t.status", "t.execution_scope_id", "t.outcome_revision", "transaction_timestamp()", &args)
	if in.After != nil {
		query += ` AND (t.created_at,t.id)<(` + bindTaskArg(&args, in.After.CreatedAt) + `,` + bindTaskArg(&args, in.After.ID) + `)`
	}
	query += ` ORDER BY t.created_at DESC,t.id DESC LIMIT ` + bindTaskArg(&args, in.Limit) + `
), summaries AS (
 SELECT page.*,scope.phase AS executionphase,scope.created_at AS confirmedat,
  scope.command_kind AS scopekind,scope.run_id AS scoperunid,scope.root_job_id AS scoperootid,
  terminal.recorded_at AS endedat,
  CASE WHEN page.status='failed' THEN ` + effectiveTaskCause + ` END AS failurecause
 FROM page
 LEFT JOIN creation_task_execution_scopes scope ON scope.workspace_id=page.workspaceid AND scope.video_task_id=page.id
  AND scope.root_job_id=page.execution_scope_id
 LEFT JOIN creation_task_outcome_events terminal ON terminal.workspace_id=page.workspaceid AND terminal.video_task_id=page.id
  AND terminal.revision=page.outcome_revision AND terminal.status=page.status
  AND terminal.status IN ('succeeded','failed','canceled','user_not_continued')
 LEFT JOIN LATERAL (SELECT terminal.* WHERE terminal.status='failed') failure ON true
 ` + taskCauseSources("transaction_timestamp()") + `
)
SELECT transaction_timestamp(),COALESCE(jsonb_agg(to_jsonb(summaries) ORDER BY createdat DESC,id DESC),'[]'::jsonb) FROM summaries`
	var out creation.TaskListResult
	var raw []byte
	if err := r.tx.QueryRowContext(ctx, query, args...).Scan(&out.ReadAt, &raw); err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out.Items); err != nil {
		return creation.TaskListResult{}, err
	}
	out.ReadAt = out.ReadAt.UTC()
	for i := range out.Items {
		out.Items[i].CreatedAt = out.Items[i].CreatedAt.UTC()
		out.Items[i].UpdatedAt = out.Items[i].UpdatedAt.UTC()
	}
	return out, nil
}

func (r *taskReader) CountTaskOutcomes(ctx context.Context, workspaceID string, windows []creation.TaskCreationWindow, asOf, readAt *time.Time, filters creation.TaskFilters) (creation.TaskOutcomeCounts, error) {
	var out creation.TaskOutcomeCounts
	if len(windows) == 0 {
		return out, kernel.ErrInvalid
	}
	source, status, revision, cutoff, args := taskOutcomeCohort(workspaceID, windows, asOf, readAt, filters)
	query := `WITH selected AS (SELECT t.workspace_id,t.id,` + status + ` AS status,` + revision + ` AS revision` + source + `),
 states AS (
 SELECT t.status,history.first_terminal,COALESCE(history.recovered,false) AS recovered,
  COALESCE(scope.phase,'unknown') AS phase,COALESCE(w.kind,'unknown') AS wait_stage,
  ` + effectiveTaskCause + ` AS code
 FROM selected t
 LEFT JOIN LATERAL (
  SELECT (array_agg(e.status ORDER BY e.revision) FILTER (WHERE e.status IN ('succeeded','failed','canceled','user_not_continued')))[1] AS first_terminal,
   bool_or(e.scope_id IS NOT NULL AND e.status IN ('queued','running') AND
    (e.previous_status IN ('failed','canceled') OR e.resume_expiry_event_id IS NOT NULL)) AS recovered
  FROM creation_task_outcome_events e
  WHERE e.workspace_id=t.workspace_id AND e.video_task_id=t.id AND e.revision<=t.revision
    AND e.recorded_at<=` + cutoff + `
 ) history ON true
 LEFT JOIN creation_task_outcome_events failure ON failure.workspace_id=t.workspace_id AND failure.video_task_id=t.id
  AND failure.revision=t.revision AND failure.status=t.status AND t.status IN ('failed','user_not_continued')
 LEFT JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id AND w.id=failure.wait_id
 LEFT JOIN creation_task_execution_scopes scope ON scope.workspace_id=failure.workspace_id AND scope.root_job_id=failure.scope_id
 ` + taskCauseSources(cutoff) + `
 ), causes AS (
  SELECT phase,code,count(*) AS tasks FROM states WHERE status='failed' GROUP BY phase,code
 ), uncontinued AS (
  SELECT wait_stage AS stage,count(*) AS tasks FROM states WHERE status='user_not_continued' GROUP BY wait_stage
 ), final_versions AS (
  SELECT DISTINCT f.workspace_id,f.work_version_id
  FROM selected t
  JOIN creation_task_execution_scopes s ON s.workspace_id=t.workspace_id AND s.video_task_id=t.id
  JOIN creation_task_final_outputs f ON f.workspace_id=s.workspace_id AND f.scope_id=s.root_job_id
  JOIN media_task_assessment_sources technical ON technical.workspace_id=f.workspace_id
    AND technical.work_version_id=f.work_version_id AND technical.technical_result_id=f.result_id
    AND technical.stream='technical' AND technical.recorded_at<=` + cutoff + `
 ), latest_assessments AS (
  SELECT DISTINCT ON (a.workspace_id,a.work_version_id,a.stream) a.stream,a.state
  FROM final_versions v
  JOIN media_task_assessment_sources a ON a.workspace_id=v.workspace_id AND a.work_version_id=v.work_version_id
  WHERE a.stream IN ('machine_review','manual_review','acceptance') AND a.recorded_at<=` + cutoff + `
  ORDER BY a.workspace_id,a.work_version_id,a.stream,a.revision DESC
 ), version_metrics AS (
  SELECT (SELECT count(*) FROM final_versions) AS total,
   count(*) FILTER (WHERE stream='machine_review' AND state='passed') AS machine_passed,
   count(*) FILTER (WHERE stream='machine_review' AND state='rejected') AS machine_rejected,
   count(*) FILTER (WHERE stream='manual_review' AND state='passed') AS manual_passed,
   count(*) FILTER (WHERE stream='manual_review' AND state='rejected') AS manual_rejected,
   count(*) FILTER (WHERE stream='acceptance' AND state='accepted') AS accepted,
   count(*) FILTER (WHERE stream='acceptance' AND state='needs_repair') AS needs_repair,
   count(*) FILTER (WHERE stream='acceptance' AND state='declined') AS declined
  FROM latest_assessments
 ), latest_submissions AS (
  SELECT DISTINCT ON (a.workspace_id,a.attempt_id) a.state
  FROM selected t
  JOIN workflow_task_run_sources run ON run.workspace_id=t.workspace_id AND run.video_task_id=t.id
  JOIN ai_task_submission_sources a ON a.workspace_id=run.workspace_id AND a.run_id=run.id
  WHERE a.recorded_at<=` + cutoff + `
  ORDER BY a.workspace_id,a.attempt_id,a.sequence DESC
 ), provider_metrics AS (
  SELECT count(*) AS total,
   count(*) FILTER (WHERE state='succeeded') AS succeeded,
   count(*) FILTER (WHERE state IN ('failed','rejected')) AS failed,
   count(*) FILTER (WHERE state IN ('accepted','unknown')) AS unfinished
  FROM latest_submissions
 )
 SELECT statement_timestamp(),count(*),count(*) FILTER (WHERE status='succeeded'),
 count(*) FILTER (WHERE status='failed'),count(*) FILTER (WHERE status='canceled'),
 count(*) FILTER (WHERE status='user_not_continued'),
 count(*) FILTER (WHERE first_terminal='succeeded'),count(*) FILTER (WHERE first_terminal='failed'),
 count(*) FILTER (WHERE first_terminal='canceled'),count(*) FILTER (WHERE first_terminal='user_not_continued'),
 count(*) FILTER (WHERE recovered),count(*) FILTER (WHERE recovered AND status='succeeded'),
 count(*) FILTER (WHERE recovered AND status='failed'),count(*) FILTER (WHERE recovered AND status='canceled'),
 count(*) FILTER (WHERE recovered AND status='user_not_continued'),
 COALESCE((SELECT jsonb_agg(to_jsonb(causes) ORDER BY phase,code) FROM causes),'[]'::jsonb),
 COALESCE((SELECT jsonb_agg(to_jsonb(uncontinued) ORDER BY stage) FROM uncontinued),'[]'::jsonb),
 (SELECT total FROM version_metrics),
 (SELECT machine_passed FROM version_metrics),(SELECT machine_rejected FROM version_metrics),
 (SELECT manual_passed FROM version_metrics),(SELECT manual_rejected FROM version_metrics),
 (SELECT accepted FROM version_metrics),(SELECT needs_repair FROM version_metrics),(SELECT declined FROM version_metrics),
 (SELECT total FROM provider_metrics),(SELECT succeeded FROM provider_metrics),
 (SELECT failed FROM provider_metrics),(SELECT unfinished FROM provider_metrics)
 FROM states`
	var causes, uncontinued []byte
	err := r.tx.QueryRowContext(ctx, query, args...).Scan(&out.ReadAt, &out.Total, &out.Succeeded, &out.Failed, &out.Canceled, &out.Expired,
		&out.FirstRound.Succeeded, &out.FirstRound.Failed, &out.FirstRound.Canceled, &out.FirstRound.Expired,
		&out.Recovery.Total, &out.Recovery.Succeeded, &out.Recovery.Failed, &out.Recovery.Canceled, &out.Recovery.Expired, &causes, &uncontinued,
		&out.VersionMetrics.Total,
		&out.VersionMetrics.MachineReview.Passed, &out.VersionMetrics.MachineReview.Rejected,
		&out.VersionMetrics.ManualReview.Passed, &out.VersionMetrics.ManualReview.Rejected,
		&out.VersionMetrics.Acceptance.Accepted, &out.VersionMetrics.Acceptance.NeedsRepair, &out.VersionMetrics.Acceptance.Declined,
		&out.ProviderAttempts.Total, &out.ProviderAttempts.Succeeded, &out.ProviderAttempts.Failed, &out.ProviderAttempts.Unfinished)
	if err != nil {
		return out, err
	}
	out.FirstRound.Total = out.Total
	out.ReadAt = out.ReadAt.UTC()
	if err := json.Unmarshal(causes, &out.FailureCauses); err != nil {
		return out, err
	}
	return out, json.Unmarshal(uncontinued, &out.UserNotContinuedByStage)
}

func taskOutcomeCohort(workspaceID string, windows []creation.TaskCreationWindow, asOf, readAt *time.Time, filters creation.TaskFilters) (source, status, revision, cutoff string, args []any) {
	clock := "statement_timestamp()"
	args = []any{ceilStoredTimestamp(windows[0].From), ceilStoredTimestamp(windows[len(windows)-1].Before), asOf}
	if readAt != nil {
		clock = "$4::timestamptz"
		args = append(args, *readAt)
	}
	cutoff = "COALESCE($3::timestamptz," + clock + ")"
	// The current cohort follows transaction visibility. Creation timestamps
	// come from the application clock and also serve as calendar filter inputs.
	live := "($3::timestamptz IS NULL)"
	eventRequired := "NOT " + live
	if readAt != nil {
		// A snapshot also needs the immutable timestamp of the exact live revision.
		eventRequired = "(NOT " + live + " OR e.revision=t.outcome_revision)"
	}
	query := ` FROM creation_video_tasks t`
	if filters.ActorID != nil || filters.SkillID != nil {
		query += ` JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id`
	}
	query += `
 LEFT JOIN LATERAL (
  SELECT e.status,e.revision,e.recorded_at,e.scope_id FROM creation_task_outcome_events e
  WHERE e.workspace_id=t.workspace_id AND e.video_task_id=t.id AND ` + eventRequired + `
  AND e.recorded_at<=` + cutoff + `
  ORDER BY e.revision DESC LIMIT 1
 ) outcome ON true
 WHERE t.kind IN ('single','variant') AND t.created_at>=$1 AND t.created_at<$2
 AND ($3 IS NULL OR (t.created_at<=$3 AND $3<=` + clock + `))`
	if workspaceID != "" {
		query += ` AND t.workspace_id=` + bindTaskArg(&args, workspaceID)
	}
	historicalStatus := "outcome.status"
	if filters.Status != nil && (*filters.Status == "awaiting_confirmation" || *filters.Status == "queued") {
		// Admissions and the original confirmation path predate the outcome stream.
		historicalStatus = `COALESCE(outcome.status,(
 SELECT CASE e.kind WHEN 'stage_queued' THEN 'queued' ELSE 'awaiting_confirmation' END
 FROM creation_task_events e
 WHERE e.workspace_id=t.workspace_id AND e.video_task_id=t.id
  AND e.kind IN ('admitted','stage_queued') AND e.recorded_at<=` + cutoff + `
 ORDER BY e.sequence DESC LIMIT 1))`
	}
	status = "CASE WHEN " + live + " THEN t.status ELSE " + historicalStatus + " END"
	revision = "CASE WHEN " + live + " THEN t.outcome_revision ELSE COALESCE(outcome.revision,0) END"
	scope := "CASE WHEN " + live + " THEN t.execution_scope_id ELSE outcome.scope_id END"
	query += taskFilterPredicate(filters, status, scope, revision, cutoff, &args)
	if len(windows) > 1 {
		query += taskWindowPredicate(windows, &args)
	}
	return query, status, revision, cutoff, args
}

// TaskOutcomeRows provides creation-owned source facts for a report's
// transaction. No event by a historical cutoff means no proved terminal state.
func (r *taskReader) TaskOutcomeRows(ctx context.Context, workspaceID string, windows []creation.TaskCreationWindow, asOf *time.Time, readAt time.Time, limit int, filters creation.TaskFilters) ([]creation.TaskOutcomeRow, error) {
	if len(windows) == 0 || limit < 1 {
		return nil, kernel.ErrInvalid
	}
	source, status, revision, _, args := taskOutcomeCohort(workspaceID, windows, asOf, &readAt, filters)
	query := `SELECT t.id::text,t.workspace_id::text,t.project_id::text,t.created_at,
 COALESCE(` + status + `,''),` + revision + `,outcome.recorded_at` +
		source + ` ORDER BY t.created_at DESC,t.id DESC LIMIT $` + strconv.Itoa(len(args)+1)
	rows, err := r.tx.QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []creation.TaskOutcomeRow{}
	for rows.Next() {
		var row creation.TaskOutcomeRow
		if err := rows.Scan(&row.ID, &row.WorkspaceID, &row.ProjectID, &row.CreatedAt, &row.Outcome, &row.Revision, &row.OutcomeAt); err != nil {
			return nil, err
		}
		row.CreatedAt = row.CreatedAt.UTC()
		items = append(items, row)
	}
	return items, rows.Err()
}

func bindTaskArg(args *[]any, v any) string {
	*args = append(*args, v)
	return "$" + strconv.Itoa(len(*args))
}

func taskWindowPredicate(windows []creation.TaskCreationWindow, args *[]any) string {
	if len(windows) == 0 {
		return ""
	}
	predicate := " AND ("
	for i, window := range windows {
		if i > 0 {
			predicate += " OR "
		}
		predicate += "(t.created_at>=" + bindTaskArg(args, ceilStoredTimestamp(window.From)) +
			" AND t.created_at<" + bindTaskArg(args, ceilStoredTimestamp(window.Before)) + ")"
	}
	return predicate + ")"
}

// taskCauseSources joins only evidence applicable to the selected immutable failure.
func taskCauseSources(cutoff string) string {
	return `
 LEFT JOIN LATERAL (
  SELECT f.reason_code FROM creation_task_events f
  JOIN workflow_task_job_sources j ON j.workspace_id=f.workspace_id AND j.run_id=f.run_id AND j.job_id=f.job_id
  WHERE failure.control_kind='' AND f.workspace_id=failure.workspace_id AND f.video_task_id=failure.video_task_id
   AND f.kind='local_execution_failed' AND f.recorded_at<=failure.recorded_at
   AND j.root_job_id=failure.scope_id AND j.cycle=failure.cycle
  ORDER BY f.recorded_at DESC,f.sequence DESC LIMIT 1
 ) local_failure ON true
 LEFT JOIN LATERAL (
  SELECT a.cause FROM ops_task_attribution_sources a
  WHERE failure.status='failed' AND a.workspace_id=failure.workspace_id AND a.task_id=failure.video_task_id AND a.failure_revision=failure.revision
    AND a.recorded_at<=` + cutoff + `
  ORDER BY a.recorded_at DESC,a.sequence DESC LIMIT 1
 ) attribution ON true
`
}

const effectiveTaskCause = `
COALESCE(attribution.cause,CASE COALESCE(NULLIF(upper(failure.control_kind),''),local_failure.reason_code)
 WHEN 'EXECUTION_INPUT_INVALID' THEN 'input_authorization'
 WHEN 'EXECUTION_POLICY_BLOCKED' THEN 'input_authorization'
 WHEN 'ATTEMPT_LIMIT' THEN 'balance_budget'
 WHEN 'BUSINESS_TIMEOUT' THEN 'network_timeout'
 WHEN 'QUEUE_EXPIRED' THEN 'network_timeout'
 WHEN 'CANCELED' THEN 'user_canceled'
 WHEN 'CANCEL_REQUESTED' THEN 'user_canceled'
 WHEN 'EXECUTION_PREPARATION_FAILED' THEN 'internal_execution'
 WHEN 'EXECUTION_DEPENDENCY_UNAVAILABLE' THEN 'internal_execution'
 ELSE 'unknown' END)`

func taskFilterPredicate(filters creation.TaskFilters, status, scope, revision, cutoff string, args *[]any) string {
	var predicate string
	for _, dimension := range []struct {
		column string
		value  *string
	}{{"t.id", filters.TaskID}, {"t.project_id", filters.ProjectID}, {"r.created_by", filters.ActorID}, {"r.skill_id", filters.SkillID}} {
		if dimension.value != nil {
			predicate += " AND " + dimension.column + "=" + bindTaskArg(args, *dimension.value)
		}
	}
	if filters.Status != nil {
		if *filters.Status == "unfinished" {
			predicate += " AND COALESCE((" + status + ") NOT IN ('succeeded','failed','canceled','user_not_continued'),true)"
		} else {
			predicate += " AND (" + status + ")=" + bindTaskArg(args, *filters.Status)
		}
	}
	if filters.FailureCause != nil {
		cause := bindTaskArg(args, *filters.FailureCause)
		predicate += " AND (" + status + ")='failed' AND COALESCE((" + `SELECT ` + effectiveTaskCause + `
 FROM creation_task_outcome_events failure` + taskCauseSources(cutoff) + `
 WHERE failure.workspace_id=t.workspace_id AND failure.video_task_id=t.id AND failure.revision=(` + revision + `)
   AND failure.status='failed' AND failure.recorded_at<=` + cutoff + "),'unknown')=" + cause
	}
	if filters.FailurePhase == nil && filters.FailureReason == nil {
		return predicate
	}
	predicate += " AND (" + status + ")='failed' AND EXISTS (" +
		"SELECT 1 FROM creation_task_execution_scopes s WHERE s.workspace_id=t.workspace_id AND s.video_task_id=t.id AND s.root_job_id=(" + scope + ")"
	if filters.FailurePhase != nil {
		predicate += " AND s.phase=" + bindTaskArg(args, *filters.FailurePhase)
	}
	if filters.FailureReason != nil {
		code := bindTaskArg(args, *filters.FailureReason)
		predicate += ` AND EXISTS (
 SELECT 1 FROM creation_task_outcome_events failure
 WHERE failure.workspace_id=t.workspace_id AND failure.video_task_id=t.id AND failure.revision=(` + revision + `)
  AND failure.scope_id=s.root_job_id AND failure.status='failed' AND failure.recorded_at<=` + cutoff + `
  AND (upper(failure.control_kind)=` + code + ` OR (failure.control_kind='' AND EXISTS (
   SELECT 1 FROM creation_task_events f
   JOIN workflow_task_job_sources j ON j.workspace_id=f.workspace_id AND j.run_id=f.run_id AND j.job_id=f.job_id
   WHERE f.workspace_id=t.workspace_id AND f.video_task_id=t.id AND f.kind='local_execution_failed'
    AND f.recorded_at<=failure.recorded_at AND f.reason_code=` + code + `
    AND j.root_job_id=failure.scope_id AND j.cycle=failure.cycle
  )))
 )`
	}
	return predicate + ")"
}

func (r *taskReader) TaskTimingEvents(ctx context.Context, tasks []creation.TaskTimingKey, asOf time.Time, limit int) ([]creation.TaskTimingEvent, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(tasks)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(ctx, `SELECT e.workspace_id::text,e.video_task_id::text,COALESCE(e.scope_id::text,''),e.cycle,e.status,e.recorded_at
		FROM jsonb_to_recordset($1::jsonb) AS selected("WorkspaceID" uuid,"TaskID" uuid)
		JOIN creation_task_outcome_events e ON e.workspace_id=selected."WorkspaceID" AND e.video_task_id=selected."TaskID"
		WHERE e.recorded_at<=$2 ORDER BY e.workspace_id,e.video_task_id,e.revision LIMIT $3`, raw, asOf.UTC().Truncate(time.Microsecond), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []creation.TaskTimingEvent
	for rows.Next() {
		var event creation.TaskTimingEvent
		if err := rows.Scan(&event.WorkspaceID, &event.TaskID, &event.ScopeID, &event.Cycle, &event.Status, &event.RecordedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// Both half-open creation bounds round up to preserve comparisons against
// PostgreSQL's microsecond timestamps. Its ordinary truncation preserves the
// inclusive as-of comparison.
func ceilStoredTimestamp(at time.Time) time.Time {
	rounded := at.Truncate(time.Microsecond)
	if rounded.Before(at) {
		return rounded.Add(time.Microsecond)
	}
	return rounded
}
