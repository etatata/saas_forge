package workflowstore

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) ReadTaskProductionSpecifications(ctx context.Context, scopes []workflow.TaskProductionScope) (map[string]workflow.TaskProductionSpecification, error) {
	out := make(map[string]workflow.TaskProductionSpecification, len(scopes))
	if len(scopes) == 0 {
		return out, nil
	}
	if len(scopes) > 101 {
		return nil, kernel.ErrInvalid
	}
	input, err := json.Marshal(scopes)
	if err != nil {
		return nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `
WITH scoped AS (
 SELECT p."TaskID" AS task_id,
  COALESCE(origin.quote_scope#>>'{storyboard,revision}',r.document_revision::text,repair.snapshot->>'revision') AS revision,
  COALESCE(origin.quote_scope#>'{storyboard,snapshot,content}',r.snapshot->'content',repair.snapshot->'content') AS content
 FROM jsonb_to_recordset($1::jsonb) AS p("WorkspaceID" uuid,"ProjectID" uuid,"TaskID" uuid,"RunID" uuid,"RootJobID" uuid,"Kind" text)
 LEFT JOIN LATERAL workflow_task_wait_recovery_origin(p."WorkspaceID",p."RunID",p."RootJobID") origin ON p."Kind"='wait_recovery'
 LEFT JOIN workflow_storyboard_releases r ON r.workspace_id=p."WorkspaceID" AND r.project_id=p."ProjectID" AND r.video_task_id=p."TaskID"
  AND ((p."Kind"='storyboard_production' AND r.job_id=p."RootJobID" AND r.run_id=p."RunID")
    OR (p."Kind"='wait_recovery' AND r.id::text=origin.quote_scope#>>'{source,commandId}'
      AND r.run_id::text=origin.quote_scope#>>'{source,runId}' AND r.job_id::text=origin.quote_scope#>>'{source,rootJobId}'
      AND r.document_revision::text=origin.quote_scope#>>'{source,commandRevision}'
      AND r.document_digest=origin.quote_scope#>>'{source,commandDigest}'))
 LEFT JOIN workflow_runs child ON p."Kind"='stage_start' AND child.workspace_id=p."WorkspaceID"
  AND child.project_id=p."ProjectID" AND child.video_task_id=p."TaskID" AND child.id=p."RunID" AND child.funding_kind='platform_repair'
 LEFT JOIN workflow_platform_repair_commands repair ON repair.workspace_id=child.workspace_id AND repair.run_id=child.id
  AND repair.repair_id=child.repair_id AND repair.root_job_id=p."RootJobID"
)
SELECT task_id::text,revision,content->>'durationMs',content->>'aspectRatio',content->>'resolution'
FROM scoped WHERE revision IS NOT NULL AND content->>'durationMs' IS NOT NULL
 AND content->>'aspectRatio' IS NOT NULL AND content->>'resolution' IS NOT NULL`, input)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var task string
		var spec workflow.TaskProductionSpecification
		if err := rows.Scan(&task, &spec.StoryboardRevision, &spec.DurationMS, &spec.AspectRatio, &spec.Resolution); err != nil {
			return nil, err
		}
		if _, duplicate := out[task]; duplicate {
			return nil, kernel.ErrConflict
		}
		out[task] = spec
	}
	return out, rows.Err()
}
