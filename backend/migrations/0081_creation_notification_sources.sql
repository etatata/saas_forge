-- Body-free owner evidence. Historical requests without an original author are
-- not guessed or backfilled into recipients. DISTINCT makes this read-only.
CREATE VIEW creation_notification_source_facts AS
 SELECT DISTINCT e.workspace_id,e.id AS event_id,e.video_task_id,t.project_id,r.created_by AS recipient_id,
 e.scope_id,e.revision,e.cycle,e.status,o.occurred_at,
 (t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle AND t.outcome_revision=e.revision AND t.status=e.status) AS is_current
 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE r.created_by IS NOT NULL AND e.status IN ('succeeded','awaiting_input','awaiting_confirmation','failed');

-- Shared task ownership is held until the notification transaction commits, so
-- a concurrent recovery cannot race the delivered/stale decision.
CREATE FUNCTION creation_lock_notification_source(wid uuid,event uuid)
 RETURNS SETOF creation_notification_source_facts LANGUAGE plpgsql AS $$
BEGIN
 PERFORM t.id FROM creation_video_tasks t
 JOIN creation_task_outcome_events e ON e.workspace_id=t.workspace_id AND e.video_task_id=t.id
 WHERE e.workspace_id=wid AND e.id=event FOR SHARE OF t;
 IF NOT FOUND THEN RETURN; END IF;
 RETURN QUERY SELECT f.* FROM creation_notification_source_facts f WHERE f.workspace_id=wid AND f.event_id=event;
END $$;
