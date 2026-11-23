-- Expose assessment states and provenance for aggregate task monitoring.
-- An empty second arm makes the view read-only and allows indexed lookups.
CREATE VIEW media_task_assessment_sources AS
SELECT workspace_id,work_version_id,stream,revision,state,recorded_at,technical_result_id
FROM work_version_assessment_events
WHERE stream IN ('technical','machine_review','manual_review','acceptance')
UNION ALL
SELECT workspace_id,work_version_id,stream,revision,state,recorded_at,technical_result_id
FROM work_version_assessment_events WHERE false;
