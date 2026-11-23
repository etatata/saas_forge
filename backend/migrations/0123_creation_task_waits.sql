CREATE TABLE creation_task_waits (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 scope_id uuid,
 cycle bigint NOT NULL CHECK(cycle>=0),
 task_revision bigint NOT NULL CHECK(task_revision>=0),
 task_status text NOT NULL,
 kind text NOT NULL,
 timeout_version integer NOT NULL CHECK(timeout_version>0),
 reminder_version integer NOT NULL CHECK(reminder_version>0),
 timeout_hours integer NOT NULL CHECK(timeout_hours BETWEEN 1 AND 1000000000),
 reminder_hours integer NOT NULL CHECK(reminder_hours>=0 AND reminder_hours<timeout_hours),
 opened_at timestamptz NOT NULL,
 remind_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL,
 UNIQUE(workspace_id,video_task_id,task_revision),
 FOREIGN KEY(workspace_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,id),
 FOREIGN KEY(workspace_id,video_task_id,scope_id) REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id),
 CHECK(scope_id IS NOT NULL OR cycle=0),
 CHECK((kind='quote' AND task_status='awaiting_confirmation') OR (kind='input' AND task_status='awaiting_input')
 OR (scope_id IS NOT NULL AND cycle>0 AND ((kind='storyboard' AND task_status='awaiting_confirmation')
  OR (kind='sample' AND task_status='running') OR (kind='recovery' AND task_status='failed')))),
 CHECK(expires_at=opened_at+timeout_hours*interval '1 hour' AND remind_at=expires_at-reminder_hours*interval '1 hour')
);

CREATE FUNCTION creation_task_wait_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_video_tasks t WHERE t.workspace_id=NEW.workspace_id AND t.id=NEW.video_task_id
  AND t.kind IN ('single','variant') AND t.status=NEW.task_status AND t.outcome_revision=NEW.task_revision AND t.execution_cycle=NEW.cycle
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
CREATE TRIGGER task_wait_source BEFORE INSERT ON creation_task_waits FOR EACH ROW EXECUTE FUNCTION creation_task_wait_source();
CREATE TRIGGER task_wait_immutable BEFORE UPDATE OR DELETE ON creation_task_waits FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER task_wait_no_truncate BEFORE TRUNCATE ON creation_task_waits FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact();

-- First-quote expiry can occur before any execution scope exists.
ALTER TABLE creation_task_outcome_events ALTER COLUMN scope_id DROP NOT NULL;
ALTER TABLE creation_task_outcome_events ADD COLUMN wait_id uuid REFERENCES creation_task_waits(id);
ALTER TABLE creation_task_outcome_events ADD CONSTRAINT task_outcome_wait_shape CHECK(
 (scope_id IS NOT NULL OR wait_id IS NOT NULL) AND
 (wait_id IS NULL OR (status='user_not_continued' AND control_source_id IS NULL))
);
-- Apply the new provenance rule to future events while retaining old history.
ALTER TABLE creation_task_outcome_events ADD CONSTRAINT task_outcome_wait_required
 CHECK (status<>'user_not_continued' OR wait_id IS NOT NULL) NOT VALID;
CREATE UNIQUE INDEX task_wait_expired_once ON creation_task_outcome_events(wait_id) WHERE wait_id IS NOT NULL;

CREATE FUNCTION creation_task_wait_expiry_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_waits w JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
  WHERE w.id=NEW.wait_id AND w.workspace_id=NEW.workspace_id AND w.video_task_id=NEW.video_task_id
  AND w.scope_id IS NOT DISTINCT FROM NEW.scope_id AND w.cycle=NEW.cycle AND w.task_revision+1=NEW.revision
  AND w.task_status=NEW.previous_status AND NEW.recorded_at>=w.expires_at AND t.outcome_revision=NEW.revision
  AND t.status=NEW.status AND t.execution_scope_id IS NOT DISTINCT FROM NEW.scope_id AND t.execution_cycle=NEW.cycle) THEN
  RAISE EXCEPTION 'TASK_WAIT_EXPIRY_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_expiry_source BEFORE INSERT ON creation_task_outcome_events FOR EACH ROW
 WHEN (NEW.wait_id IS NOT NULL) EXECUTE FUNCTION creation_task_wait_expiry_source();

CREATE OR REPLACE FUNCTION creation_execution_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 old_seq bigint; new_seq bigint;
BEGIN
 IF (NEW.execution_scope_id,NEW.execution_cycle,NEW.outcome_revision) IS DISTINCT FROM
    (OLD.execution_scope_id,OLD.execution_cycle,OLD.outcome_revision)
    OR ((OLD.execution_scope_id IS NOT NULL OR OLD.outcome_revision>0) AND NEW.status IS DISTINCT FROM OLD.status)
    OR (NEW.status='user_not_continued' AND NEW.status IS DISTINCT FROM OLD.status) THEN
  IF NEW.outcome_revision<>OLD.outcome_revision+1 OR (NEW.execution_scope_id IS NULL AND NOT (
   OLD.execution_scope_id IS NULL AND OLD.execution_cycle=0 AND NEW.execution_cycle=0 AND NEW.status='user_not_continued')) THEN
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

CREATE OR REPLACE FUNCTION creation_execution_complete() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF TG_TABLE_NAME='creation_video_tasks' THEN
  IF NEW.outcome_revision>0 AND NOT EXISTS(SELECT 1 FROM creation_task_outcome_events e
   WHERE e.workspace_id=NEW.workspace_id AND e.video_task_id=NEW.id AND e.revision=NEW.outcome_revision
   AND e.scope_id IS NOT DISTINCT FROM NEW.execution_scope_id AND e.cycle=NEW.execution_cycle AND e.status=NEW.status) THEN
   RAISE EXCEPTION 'TASK_OUTCOME_EVENT_MISSING';
  END IF;
 ELSE
  IF NOT EXISTS(SELECT 1 FROM creation_task_outcome_outbox o WHERE o.event_id=NEW.id) THEN
   RAISE EXCEPTION 'TASK_OUTCOME_OUTBOX_MISSING';
  END IF;
 END IF;
 RETURN NULL;
END$$;
