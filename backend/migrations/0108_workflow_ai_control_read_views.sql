-- workflow owns the execution provenance consumed by AI control maintenance.
-- Only immutable identity/funding fields are exposed; no payload, task state or
-- scheduling fields cross this read port. An always-empty UNION ALL arm makes
-- each view non-updatable without a DISTINCT/grouping barrier: joins from an
-- exact attempt can retain parameterized index lookups into the source tables.
-- The domain guard permits their read consumption only by ai and workflow.
CREATE VIEW workflow_ai_control_run_sources AS
 SELECT workspace_id,id,project_id,video_task_id,request_id,
 workflow_type,funding_kind,repair_id FROM workflow_runs
 UNION ALL
 SELECT workspace_id,id,project_id,video_task_id,request_id,
 workflow_type,funding_kind,repair_id FROM workflow_runs WHERE false;

CREATE VIEW workflow_ai_control_job_sources AS
 SELECT workspace_id,id,run_id FROM workflow_jobs
 UNION ALL
 SELECT workspace_id,id,run_id FROM workflow_jobs WHERE false;
