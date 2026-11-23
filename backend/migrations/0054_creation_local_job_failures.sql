ALTER TABLE workflow_runs ADD CONSTRAINT workflow_run_task_request_identity UNIQUE(workspace_id,id,video_task_id,request_id);
ALTER TABLE workflow_job_results ADD CONSTRAINT workflow_result_status_identity UNIQUE(workspace_id,run_id,job_id,fence,id,status);
ALTER TABLE creation_task_events
 ADD COLUMN request_id uuid,
 ADD COLUMN job_id uuid,
 ADD COLUMN job_result_id uuid,
 ADD COLUMN job_fence bigint,
 ADD COLUMN result_status text,
 DROP CONSTRAINT creation_confirmation_outcome_shape,
 ADD CONSTRAINT creation_confirmation_outcome_shape CHECK(
  (kind='stage_queued' AND confirmation_id IS NOT NULL AND billing_unit_id IS NOT NULL AND run_id IS NOT NULL AND actor_id IS NOT NULL AND reason_code IS NULL AND action_digest IS NULL)
  OR (kind='confirmation_rejected' AND confirmation_id IS NOT NULL AND billing_unit_id IS NOT NULL AND run_id IS NULL AND actor_id IS NOT NULL AND action_digest IS NOT NULL AND reason_code IS NOT NULL)
  OR (kind='local_execution_failed' AND confirmation_id IS NULL AND billing_unit_id IS NULL AND actor_id IS NULL AND action_digest IS NULL AND run_id IS NOT NULL)
  OR (kind NOT IN ('stage_queued','confirmation_rejected','local_execution_failed') AND confirmation_id IS NULL AND billing_unit_id IS NULL AND run_id IS NULL AND actor_id IS NULL AND action_digest IS NULL)
 ),
 ADD CONSTRAINT creation_local_failure_shape CHECK(
  (kind='local_execution_failed' AND request_id IS NOT NULL AND job_id IS NOT NULL AND job_result_id IS NOT NULL AND job_fence IS NOT NULL AND job_fence>0 AND result_status IS NOT NULL AND result_status='failed'
   AND reason_code IS NOT NULL AND reason_code IN ('EXECUTION_INPUT_INVALID','EXECUTION_POLICY_BLOCKED','EXECUTION_DEPENDENCY_UNAVAILABLE','EXECUTION_PREPARATION_FAILED') AND recorded_at>=occurred_at AND details='{}'::jsonb)
  OR (kind<>'local_execution_failed' AND request_id IS NULL AND job_id IS NULL AND job_result_id IS NULL AND job_fence IS NULL AND result_status IS NULL)
 ),
 ADD CONSTRAINT creation_local_failure_run_fk FOREIGN KEY(workspace_id,run_id,video_task_id,request_id) REFERENCES workflow_runs(workspace_id,id,video_task_id,request_id),
 ADD CONSTRAINT creation_local_failure_result_fk FOREIGN KEY(workspace_id,run_id,job_id,job_fence,job_result_id,result_status) REFERENCES workflow_job_results(workspace_id,run_id,job_id,fence,id,status);
CREATE UNIQUE INDEX creation_local_failure_once ON creation_task_events(workspace_id,job_result_id) WHERE kind='local_execution_failed';
