-- Expose only the identity and timing of a committed workflow result.
CREATE VIEW workflow_task_result_times AS
SELECT r.workspace_id, r.run_id, r.job_id, r.id AS result_id,
       r.created_at AS occurred_at,
       COALESCE(closed.recorded_at, r.created_at) AS recorded_at
FROM workflow_job_results r
LEFT JOIN LATERAL (
    SELECT t.recorded_at
    FROM workflow_job_timing_events t
    WHERE t.workspace_id = r.workspace_id AND t.run_id = r.run_id
      AND t.job_id = r.job_id AND t.fence = r.fence AND t.kind = 'closed'
    ORDER BY t.revision DESC
    LIMIT 1
) closed ON true;
