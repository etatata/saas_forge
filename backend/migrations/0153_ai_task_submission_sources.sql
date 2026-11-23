-- A permit or local failure alone does not show that a submission reached transport.
CREATE VIEW ai_task_submission_sources AS
SELECT a.workspace_id,a.run_id,a.job_id,a.id AS attempt_id,a.attempt_number,
       s.sequence,s.state,s.observed_at,COALESCE(s.recorded_at,s.observed_at) AS recorded_at
FROM ai_attempts a
JOIN ai_submission_observations s ON s.workspace_id=a.workspace_id AND s.attempt_id=a.id
WHERE s.state<>'submitting'
  AND (s.state IN ('accepted','succeeded','failed') OR s.external_id<>'' OR s.request_id<>'' OR EXISTS (
       SELECT 1 FROM ai_attempt_evidence e
       WHERE e.workspace_id=a.workspace_id AND e.attempt_id=a.id AND e.direction='response'
         AND (e.transport_state='response_received' OR (e.transport_state='transport_failed' AND e.provider_wait_state='pending'))
         AND COALESCE(e.recorded_at,e.observed_at)<=COALESCE(s.recorded_at,s.observed_at)
  ));

-- An empty second arm makes this indexed identity view read-only.
CREATE VIEW workflow_task_run_sources AS
SELECT workspace_id,id,video_task_id FROM workflow_runs
UNION ALL
SELECT workspace_id,id,video_task_id FROM workflow_runs WHERE false;
