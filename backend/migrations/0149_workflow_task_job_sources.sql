-- Shared, read-only mapping from a job's original graph to the task scope.
CREATE VIEW workflow_task_job_sources AS
SELECT j.workspace_id,j.run_id,j.id AS job_id,j.created_at,
 COALESCE(sample.root_job_id,g.root_job_id,j.id) AS root_job_id,
 COALESCE(n.cycle,0)+COALESCE((c.document#>>'{Source,SampleCycle}')::bigint,0) AS cycle
FROM workflow_jobs j
LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=j.workspace_id AND n.job_id=j.id AND n.reused_result_id IS NULL
LEFT JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
LEFT JOIN workflow_sample_continuations c ON c.workspace_id=g.workspace_id AND c.id=g.sample_continuation_id AND c.graph_id=g.id
LEFT JOIN workflow_dags sample ON sample.workspace_id=c.workspace_id AND sample.id=c.sample_graph_id;
