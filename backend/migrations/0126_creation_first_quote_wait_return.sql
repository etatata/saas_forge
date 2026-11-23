-- Preserve the unstarted task when its merchant returns with a new quote review.
CREATE INDEX task_wait_first_quote_due ON creation_task_waits(expires_at,id)
 WHERE kind='quote' AND scope_id IS NULL;

ALTER TABLE creation_task_outcome_events
 ADD COLUMN resume_expiry_event_id uuid REFERENCES creation_task_outcome_events(id),
 DROP CONSTRAINT task_outcome_wait_shape,
 ADD CONSTRAINT task_outcome_wait_shape CHECK(
  (scope_id IS NOT NULL OR wait_id IS NOT NULL OR resume_expiry_event_id IS NOT NULL) AND
  (wait_id IS NULL OR (status='user_not_continued' AND control_source_id IS NULL)) AND
  (resume_expiry_event_id IS NULL OR (scope_id IS NULL AND cycle=0 AND wait_id IS NULL AND control_source_id IS NULL
   AND previous_status='user_not_continued' AND status='awaiting_confirmation'))
 );
CREATE UNIQUE INDEX task_wait_return_once ON creation_task_outcome_events(resume_expiry_event_id)
 WHERE resume_expiry_event_id IS NOT NULL;

CREATE FUNCTION creation_first_quote_wait_return_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_outcome_events e
  JOIN creation_task_waits w ON w.id=e.wait_id JOIN creation_task_outcome_outbox o ON o.event_id=e.id
  JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
  WHERE e.id=NEW.resume_expiry_event_id AND e.workspace_id=NEW.workspace_id AND e.video_task_id=NEW.video_task_id
  AND e.scope_id IS NULL AND e.cycle=0 AND e.status='user_not_continued' AND w.kind='quote'
  AND e.revision+1=NEW.revision AND t.outcome_revision=NEW.revision AND t.status=NEW.status
  AND t.execution_scope_id IS NULL AND t.execution_cycle=0) THEN
  RAISE EXCEPTION 'FIRST_QUOTE_WAIT_RETURN_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER first_quote_wait_return_source BEFORE INSERT ON creation_task_outcome_events FOR EACH ROW
 WHEN (NEW.resume_expiry_event_id IS NOT NULL) EXECUTE FUNCTION creation_first_quote_wait_return_source();

CREATE FUNCTION creation_first_quote_wait_return_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_waits w
  WHERE w.workspace_id=NEW.workspace_id AND w.video_task_id=NEW.video_task_id AND w.scope_id IS NULL
  AND w.cycle=0 AND w.task_revision=NEW.revision AND w.task_status=NEW.status AND w.kind='quote') THEN
  RAISE EXCEPTION 'FIRST_QUOTE_WAIT_RETURN_NOT_RECORDED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER first_quote_wait_return_complete AFTER INSERT ON creation_task_outcome_events
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.resume_expiry_event_id IS NOT NULL)
 EXECUTE FUNCTION creation_first_quote_wait_return_complete();

CREATE OR REPLACE FUNCTION creation_execution_projection_guard()RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 old_seq bigint; new_seq bigint;
BEGIN
 IF (NEW.execution_scope_id,NEW.execution_cycle,NEW.outcome_revision) IS DISTINCT FROM
    (OLD.execution_scope_id,OLD.execution_cycle,OLD.outcome_revision)
    OR ((OLD.execution_scope_id IS NOT NULL OR OLD.outcome_revision>0) AND NEW.status IS DISTINCT FROM OLD.status)
    OR (NEW.status='user_not_continued' AND NEW.status IS DISTINCT FROM OLD.status) THEN
  IF NEW.outcome_revision<>OLD.outcome_revision+1 OR (NEW.execution_scope_id IS NULL AND NOT (
   OLD.execution_scope_id IS NULL AND OLD.execution_cycle=0 AND NEW.execution_cycle=0 AND (
    NEW.status='user_not_continued' OR (OLD.status='user_not_continued' AND NEW.status='awaiting_confirmation')))) THEN
   RAISE EXCEPTION 'TASK_OUTCOME_REVISION_CONFLICT';
  END IF;
  IF NEW.execution_scope_id=OLD.execution_scope_id AND NEW.execution_cycle<OLD.execution_cycle THEN
   RAISE EXCEPTION 'TASK_OUTCOME_CYCLE_CONFLICT';
  END IF;
  IF NEW.execution_scope_id IS DISTINCT FROM OLD.execution_scope_id AND OLD.execution_scope_id IS NOT NULL THEN
   SELECT sequence INTO old_seq FROM creation_task_execution_scopes WHERE workspace_id=OLD.workspace_id AND root_job_id=OLD.execution_scope_id;
   SELECT sequence INTO new_seq FROM creation_task_execution_scopes WHERE workspace_id=NEW.workspace_id AND root_job_id=NEW.execution_scope_id;
   IF new_seq<=old_seq THEN RAISE EXCEPTION 'TASK_OUTCOME_SCOPE_CONFLICT'; END IF;
  END IF;
 END IF;
 RETURN NEW;
END$$;

CREATE OR REPLACE VIEW creation_notification_source_facts AS
 SELECT DISTINCT e.workspace_id,e.id AS event_id,e.video_task_id,t.project_id,r.created_by AS recipient_id,
 e.scope_id,e.revision,e.cycle,e.status,o.occurred_at,
 (t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle AND t.outcome_revision=e.revision AND t.status=e.status) AS is_current,e.control_kind
 FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE e.scope_id IS NOT NULL AND r.created_by IS NOT NULL AND (e.status IN ('succeeded','awaiting_input','awaiting_confirmation','failed') OR e.control_kind<>'');
