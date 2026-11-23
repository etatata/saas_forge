CREATE OR REPLACE FUNCTION creation_task_control_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.execution_scope_id=NEW.execution_scope_id AND NEW.status NOT IN ('failed','canceled')
  AND EXISTS(SELECT 1 FROM creation_task_control_receipts r
   WHERE r.workspace_id=OLD.workspace_id AND r.video_task_id=OLD.id AND r.scope_id=OLD.execution_scope_id
    AND r.outcome='applied' AND r.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')) THEN
  -- The expiry event and its deadline are checked by the existing event
  -- guards. Ending the wait leaves the original execution scope closed.
  IF NOT (OLD.status='failed' AND NEW.status='user_not_continued'
   AND NEW.execution_cycle=OLD.execution_cycle AND NEW.outcome_revision=OLD.outcome_revision+1
   AND EXISTS(SELECT 1 FROM creation_task_waits w
    JOIN billing_marketing_preview_regenerations r ON r.workspace_id=w.workspace_id
     AND r.video_task_id=w.video_task_id AND r.root_job_id=w.scope_id AND r.kind='keyframe'
    WHERE w.workspace_id=OLD.workspace_id AND w.video_task_id=OLD.id AND w.scope_id=OLD.execution_scope_id
     AND w.cycle=OLD.execution_cycle AND w.task_revision=OLD.outcome_revision
     AND w.task_status='failed' AND w.kind='recovery')) THEN
   RAISE EXCEPTION 'TASK_CONTROL_SCOPE_CLOSED';
  END IF;
 END IF;
 RETURN NEW;
END $$;
