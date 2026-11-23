-- Batch marketing parents use the same first-quote wait as single tasks.
-- Keep the database provenance guard aligned with the domain wait policy.
CREATE OR REPLACE FUNCTION creation_task_wait_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_video_tasks t WHERE t.workspace_id=NEW.workspace_id AND t.id=NEW.video_task_id
  AND (t.kind IN ('single','variant') OR (t.kind='batch_parent' AND NEW.kind='quote')) AND t.status=NEW.task_status AND t.outcome_revision=NEW.task_revision AND t.execution_cycle=NEW.cycle
  AND t.execution_scope_id IS NOT DISTINCT FROM NEW.scope_id) THEN
  RAISE EXCEPTION 'TASK_WAIT_SOURCE_STALE';
 END IF;
 IF (SELECT count(*) FROM platform_operation_parameter_versions p WHERE p.state='published'
  AND (p.parameter_key,p.version,p.value) IN (('user_inactive_timeout_hours',NEW.timeout_version,to_jsonb(NEW.timeout_hours)),
  ('user_inactive_reminder_hours',NEW.reminder_version,to_jsonb(NEW.reminder_hours))))<>2 THEN
  RAISE EXCEPTION 'TASK_WAIT_POLICY_INVALID';
 END IF;
 RETURN NEW;
END $$;
