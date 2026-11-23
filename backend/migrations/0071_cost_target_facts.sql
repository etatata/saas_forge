-- Owner-maintained, non-updatable projections for financial ownership checks.
-- These views expose no draft, payload, file or provider parameters.
CREATE VIEW workflow_cost_target_facts AS
 SELECT DISTINCT workspace_id,billing_unit_id,video_task_id FROM workflow_runs;
CREATE VIEW creation_cost_task_facts AS
 SELECT DISTINCT workspace_id,id AS task_id,request_id,kind FROM creation_video_tasks;
