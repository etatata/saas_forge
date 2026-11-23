CREATE TABLE ops_task_input_actions (
 sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 id uuid NOT NULL UNIQUE,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 kind text NOT NULL,
 actor_id uuid NOT NULL,
 -- The deferred source check binds this to the request's merchant without
 -- taking an account lock after the project lock.
 recipient_id uuid NOT NULL,
 action_id uuid NOT NULL,
 request_id uuid,
 submission_id uuid,
 task_revision bigint NOT NULL CHECK(task_revision>=0),
 body text NOT NULL CHECK(char_length(body)<=4000),
 decision text NOT NULL,
 recorded_at timestamptz NOT NULL,
 UNIQUE(workspace_id,video_task_id,id),
 UNIQUE(workspace_id,video_task_id,actor_id,kind,action_id),
 FOREIGN KEY(workspace_id,project_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,video_task_id,request_id) REFERENCES ops_task_input_actions(workspace_id,video_task_id,id),
 FOREIGN KEY(workspace_id,video_task_id,submission_id) REFERENCES ops_task_input_actions(workspace_id,video_task_id,id),
 CHECK((kind='request' AND request_id IS NULL AND submission_id IS NULL AND body<>'' AND decision='')
  OR (kind='submission' AND request_id IS NOT NULL AND actor_id=recipient_id AND body<>'' AND decision='')
  OR (kind='review' AND request_id IS NOT NULL AND submission_id IS NOT NULL
   AND ((decision='approved' AND body='') OR (decision='returned' AND body<>''))))
);
CREATE INDEX ops_task_input_latest ON ops_task_input_actions(workspace_id,project_id,video_task_id,kind,sequence DESC);
CREATE INDEX ops_task_input_recipient ON ops_task_input_actions(workspace_id,project_id,recipient_id,video_task_id) WHERE kind='request';
CREATE UNIQUE INDEX ops_task_input_review_once ON ops_task_input_actions(submission_id) WHERE kind='review';
CREATE UNIQUE INDEX ops_task_input_request_revision ON ops_task_input_actions(workspace_id,video_task_id,task_revision) WHERE kind='request';

CREATE INDEX ops_task_input_submissions ON ops_task_input_actions(request_id,sequence DESC) WHERE kind='submission';

CREATE FUNCTION creation_task_input_accepts_action(wid uuid, task uuid, revision bigint, action_kind text, action_time timestamptz)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(
  SELECT 1 FROM creation_video_tasks t
  LEFT JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id
   AND w.task_revision=t.outcome_revision AND w.task_status=t.status AND w.scope_id IS NULL AND w.cycle=0
  WHERE t.workspace_id=wid AND t.id=task AND t.outcome_revision=revision AND t.execution_scope_id IS NULL AND t.execution_cycle=0
   AND ((t.status='awaiting_confirmation' AND action_kind='request' AND t.outcome_revision=0 AND w.id IS NULL)
    OR (((t.status='awaiting_confirmation' AND action_kind='request' AND w.kind='quote')
      OR (t.status='awaiting_input' AND action_kind IN ('submission','review') AND w.kind='input'))
     AND action_time>=w.opened_at AND action_time<w.expires_at)
    OR (t.status='user_not_continued' AND action_kind='submission' AND EXISTS(
     SELECT 1 FROM creation_task_outcome_events e JOIN creation_task_waits expired ON expired.id=e.wait_id
     WHERE e.workspace_id=wid AND e.video_task_id=task AND e.revision=revision AND e.status='user_not_continued'
      AND expired.kind='input' AND expired.scope_id IS NULL AND expired.cycle=0
    )))
 )
$$;

CREATE FUNCTION ops_task_input_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'TASK_INPUT_ACTION_IMMUTABLE';
END $$;
CREATE TRIGGER ops_task_input_immutable BEFORE UPDATE OR DELETE ON ops_task_input_actions
 FOR EACH ROW EXECUTE FUNCTION ops_task_input_immutable();

CREATE FUNCTION ops_task_input_validate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT creation_task_input_accepts_action(NEW.workspace_id,NEW.video_task_id,NEW.task_revision,NEW.kind,NEW.recorded_at) THEN
  RAISE EXCEPTION 'TASK_INPUT_WAIT_NOT_CURRENT';
 END IF;
 IF NEW.kind<>'submission' AND NOT EXISTS(SELECT 1 FROM admin_users WHERE id=NEW.actor_id) THEN
  RAISE EXCEPTION 'TASK_INPUT_ADMIN_REQUIRED';
 END IF;
 IF NEW.kind<>'request' AND NOT EXISTS(
  SELECT 1 FROM ops_task_input_actions a WHERE a.id=NEW.request_id AND a.kind='request'
  AND a.recipient_id=NEW.recipient_id AND a.task_revision<NEW.task_revision
 ) THEN
  RAISE EXCEPTION 'TASK_INPUT_REQUEST_INVALID';
 END IF;
 IF NEW.kind<>'request' AND NEW.submission_id IS DISTINCT FROM (
  SELECT a.id FROM ops_task_input_actions a WHERE a.request_id=NEW.request_id AND a.kind='submission'
  ORDER BY a.sequence DESC LIMIT 1
 ) THEN
  RAISE EXCEPTION 'TASK_INPUT_SUBMISSION_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_task_input_validate BEFORE INSERT ON ops_task_input_actions
 FOR EACH ROW EXECUTE FUNCTION ops_task_input_validate();

ALTER TABLE creation_task_outcome_events
 ADD COLUMN input_action_id uuid UNIQUE REFERENCES ops_task_input_actions(id),
 DROP CONSTRAINT task_outcome_wait_shape,
 ADD CONSTRAINT task_outcome_wait_shape CHECK(
  (scope_id IS NOT NULL OR wait_id IS NOT NULL OR resume_expiry_event_id IS NOT NULL OR input_action_id IS NOT NULL) AND
  (wait_id IS NULL OR (status='user_not_continued' AND control_source_id IS NULL)) AND
  (resume_expiry_event_id IS NULL OR (cycle=0 AND wait_id IS NULL AND control_source_id IS NULL AND previous_status='user_not_continued'
   AND ((scope_id IS NULL AND status='awaiting_confirmation') OR (scope_id IS NOT NULL AND status='queued')))) AND
  (input_action_id IS NULL OR (scope_id IS NULL AND cycle=0 AND wait_id IS NULL AND resume_expiry_event_id IS NULL
   AND control_source_id IS NULL AND control_kind='' AND (
    (previous_status IN ('awaiting_confirmation','user_not_continued') AND status='awaiting_input') OR
    (previous_status='awaiting_input' AND status='awaiting_confirmation'))))
 );

CREATE FUNCTION ops_task_input_authorizes_wait(wid uuid, task uuid, action uuid, revision bigint, source_status text, target_status text)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM ops_task_input_actions a
  WHERE a.id=action AND a.workspace_id=wid AND a.video_task_id=task AND a.task_revision+1=revision
  AND ((target_status='awaiting_input' AND ((source_status='awaiting_confirmation' AND a.kind='request')
    OR (source_status='user_not_continued' AND a.kind='submission')))
   OR (target_status='awaiting_confirmation' AND a.kind='review' AND a.decision='approved')))
$$;

CREATE FUNCTION creation_task_input_wait_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT ops_task_input_authorizes_wait(NEW.workspace_id,NEW.video_task_id,NEW.input_action_id,NEW.revision,NEW.previous_status,NEW.status)
  OR NOT EXISTS(SELECT 1 FROM creation_task_waits w
   WHERE w.workspace_id=NEW.workspace_id AND w.video_task_id=NEW.video_task_id AND w.scope_id IS NULL
   AND w.cycle=0 AND w.task_revision=NEW.revision AND w.task_status=NEW.status
   AND w.kind=CASE NEW.status WHEN 'awaiting_input' THEN 'input' ELSE 'quote' END)
  OR (NEW.previous_status='user_not_continued' AND NOT EXISTS(
   SELECT 1 FROM creation_task_outcome_events e JOIN creation_task_waits w ON w.id=e.wait_id
   WHERE e.workspace_id=NEW.workspace_id AND e.video_task_id=NEW.video_task_id AND e.revision+1=NEW.revision
    AND e.status='user_not_continued' AND w.kind='input' AND w.scope_id IS NULL AND w.cycle=0
  )) THEN
  RAISE EXCEPTION 'TASK_INPUT_WAIT_PROOF_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_task_input_wait_complete AFTER INSERT ON creation_task_outcome_events
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.input_action_id IS NOT NULL)
 EXECUTE FUNCTION creation_task_input_wait_complete();

CREATE OR REPLACE FUNCTION creation_execution_projection_guard()RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 old_seq bigint; new_seq bigint;
BEGIN
 IF (NEW.execution_scope_id,NEW.execution_cycle,NEW.outcome_revision) IS DISTINCT FROM
    (OLD.execution_scope_id,OLD.execution_cycle,OLD.outcome_revision)
    OR ((OLD.execution_scope_id IS NOT NULL OR OLD.outcome_revision>0) AND NEW.status IS DISTINCT FROM OLD.status)
    OR (NEW.status='user_not_continued' AND NEW.status IS DISTINCT FROM OLD.status) THEN
  IF NEW.outcome_revision<>OLD.outcome_revision+1 OR (NEW.execution_scope_id IS NULL AND NOT (
   OLD.execution_scope_id IS NULL AND OLD.execution_cycle=0 AND NEW.execution_cycle=0 AND (
    NEW.status='user_not_continued' OR (OLD.status='user_not_continued' AND NEW.status='awaiting_confirmation')
    OR (OLD.status IN ('awaiting_confirmation','user_not_continued') AND NEW.status='awaiting_input')
    OR (OLD.status='awaiting_input' AND NEW.status='awaiting_confirmation')))) THEN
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

CREATE FUNCTION creation_task_input_action_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_video_tasks t
  JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.project_id=t.project_id AND r.id=t.request_id
  WHERE t.workspace_id=NEW.workspace_id AND t.id=NEW.video_task_id AND t.project_id=NEW.project_id
   AND t.kind='single' AND r.workflow_type='marketing_video' AND r.created_by=NEW.recipient_id)
  OR ((NEW.kind='request' OR NEW.decision='approved') AND NOT EXISTS(
   SELECT 1 FROM creation_task_outcome_events e WHERE e.input_action_id=NEW.id
  )) THEN
  RAISE EXCEPTION 'TASK_INPUT_ACTION_PROOF_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_task_input_action_complete AFTER INSERT ON ops_task_input_actions
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_task_input_action_complete();
