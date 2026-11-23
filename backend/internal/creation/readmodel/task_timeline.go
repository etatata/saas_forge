package creationreadmodel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func TaskTimeline(tx *sql.Tx) creation.TaskTimelineQueries { return &taskReader{tx: tx} }

func (r *taskReader) ReadTaskTimeline(ctx context.Context, id string, after *creation.TaskTimelinePosition, limit int, includeAttempts bool) (creation.TaskTimelineFacts, error) {
	const query = `
WITH task AS (
 SELECT t.id,t.workspace_id AS "workspaceId",t.project_id AS "projectId",t.request_id AS "requestId",
 t.parent_task_id AS "parentTaskId",t.variant_key AS "variantKey",t.kind,r.skill_version_id AS "skillVersionId",
 r.workflow_type AS "workflowType",t.status,t.created_at AS "createdAt",t.updated_at AS "updatedAt"
 FROM creation_video_tasks t JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE t.id=$1 AND t.kind IN ('single','variant')
), submissions AS (
 SELECT DISTINCT ON (a.attempt_id) a.*,
  first_value(a.recorded_at) OVER first_observation AS first_recorded_at,
  first_value(a.observed_at) OVER first_observation AS first_observed_at
 FROM task t JOIN workflow_task_run_sources run ON run.workspace_id=t."workspaceId" AND run.video_task_id=t.id
 JOIN ai_task_submission_sources a ON a.workspace_id=run.workspace_id AND a.run_id=run.id
 WHERE $6::boolean
 WINDOW first_observation AS (PARTITION BY a.attempt_id ORDER BY a.sequence)
 ORDER BY a.attempt_id,a.sequence DESC
), events AS (
 SELECT e.id,e.kind,e.recorded_at,e.occurred_at,e.run_id,e.job_id,
 j.root_job_id AS scope_id, s.phase,e.result_status AS status,e.reason_code,e.confirmation_id,
 NULL::uuid AS work_version_id,NULL::text AS item_key,j.cycle::text AS cycle,NULL::text AS revision,NULL::text AS attempt_number
 FROM task t JOIN creation_task_events e ON e.workspace_id=t."workspaceId" AND e.video_task_id=t.id
 LEFT JOIN workflow_task_job_sources j ON j.workspace_id=e.workspace_id AND j.run_id=e.run_id AND j.job_id=e.job_id
 LEFT JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=j.root_job_id
 UNION ALL
 SELECT e.id,'outcome',e.recorded_at,e.recorded_at,s.run_id,NULL,e.scope_id,s.phase,e.status,
 NULLIF(upper(e.control_kind),''),NULL,f.work_version_id,NULL,e.cycle::text,e.revision::text,NULL
 FROM task t JOIN creation_task_outcome_events e ON e.workspace_id=t."workspaceId" AND e.video_task_id=t.id
 LEFT JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
 LEFT JOIN creation_task_final_outputs f ON f.workspace_id=e.workspace_id AND f.scope_id=e.scope_id AND f.cycle=e.cycle AND e.status='succeeded'
 UNION ALL
 SELECT o.id,o.kind,timing.recorded_at,timing.occurred_at,o.run_id,o.job_id,j.root_job_id,s.phase,'succeeded',NULL,
 NULL,NULL,o.item_key,j.cycle::text,NULL,NULL
 FROM task t JOIN creation_stage_outputs o ON o.workspace_id=t."workspaceId" AND o.task_id=t.id
 JOIN creation_stage_publications p ON p.workspace_id=o.workspace_id AND p.output_id=o.id
 JOIN workflow_task_result_times timing ON timing.workspace_id=p.workspace_id AND timing.run_id=p.run_id
   AND timing.job_id=p.job_id AND timing.result_id=p.result_id
 LEFT JOIN workflow_task_job_sources j ON j.workspace_id=o.workspace_id AND j.run_id=o.run_id AND j.job_id=o.job_id
 LEFT JOIN creation_task_execution_scopes s ON s.workspace_id=o.workspace_id AND s.video_task_id=o.task_id AND s.root_job_id=j.root_job_id
 UNION ALL
 SELECT r.id,'storyboard_release',r.recorded_at,r.occurred_at,r.run_id,r.job_id,r.job_id,'production',NULL,NULL,
 NULL,NULL,NULL,NULL,r.document_revision::text,NULL
 FROM task t JOIN workflow_task_storyboard_sources r
   ON r.workspace_id=t."workspaceId" AND r.project_id=t."projectId" AND r.video_task_id=t.id
 UNION ALL
 SELECT a.attempt_id,'provider_attempt',a.first_recorded_at,a.first_observed_at,a.run_id,a.job_id,j.root_job_id,s.phase,a.state,
 NULL,NULL,NULL,NULL,j.cycle::text,NULL,a.attempt_number::text
 FROM submissions a
 JOIN task t ON t."workspaceId"=a.workspace_id
 LEFT JOIN workflow_task_job_sources j ON j.workspace_id=a.workspace_id AND j.run_id=a.run_id AND j.job_id=a.job_id
 LEFT JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.video_task_id=t.id AND s.root_job_id=j.root_job_id
), page AS (
 SELECT id,kind,recorded_at AS "recordedAt",occurred_at AS "occurredAt",run_id AS "runId",job_id AS "jobId",
 scope_id AS "scopeId",phase,status,reason_code AS "reasonCode",confirmation_id AS "confirmationId",
 work_version_id AS "workVersionId",item_key AS "itemKey",cycle,revision,attempt_number AS "attemptNumber"
 FROM events
 WHERE $2::timestamptz IS NULL OR (recorded_at,kind,id)<($2,$3,NULLIF($4::text,'')::uuid)
 ORDER BY recorded_at DESC,kind DESC,id DESC LIMIT $5
)
SELECT statement_timestamp(),to_jsonb(task),
 COALESCE((
   SELECT jsonb_agg(jsonb_strip_nulls(to_jsonb(page)||jsonb_build_object('storyboard',r.storyboard))
     ORDER BY page."recordedAt" DESC,page.kind DESC,page.id DESC)
   FROM page LEFT JOIN workflow_task_storyboard_sources r
     ON page.kind='storyboard_release' AND r.workspace_id=task."workspaceId" AND r.id=page.id
 ),'[]'::jsonb)
FROM task`
	var at any
	var kind, eventID string
	if after != nil {
		at, kind, eventID = after.RecordedAt, after.Kind, after.ID
	}
	var out creation.TaskTimelineFacts
	var rawTask, rawEvents []byte
	err := r.tx.QueryRowContext(ctx, query, id, at, kind, eventID, limit, includeAttempts).Scan(&out.ReadAt, &rawTask, &rawEvents)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(rawTask, &out.Task); err != nil {
		return out, err
	}
	if err := json.Unmarshal(rawEvents, &out.Events); err != nil {
		return out, err
	}
	out.ReadAt = out.ReadAt.UTC()
	out.Task.CreatedAt = out.Task.CreatedAt.UTC()
	out.Task.UpdatedAt = out.Task.UpdatedAt.UTC()
	for i := range out.Events {
		out.Events[i].OccurredAt = out.Events[i].OccurredAt.UTC()
		out.Events[i].RecordedAt = out.Events[i].RecordedAt.UTC()
	}
	return out, nil
}
