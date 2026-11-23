-- A committed continuation consumes only the matching sample cycle's wait.
CREATE FUNCTION workflow_sample_wait_continued(wid uuid, scope uuid, cycle bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_storyboard_releases r
  JOIN workflow_sample_continuations c ON c.workspace_id=r.workspace_id AND c.release_id=r.id
  JOIN workflow_dags sample ON sample.workspace_id=c.workspace_id AND sample.id=c.sample_graph_id
   AND sample.root_job_id=r.job_id AND sample.run_id=r.run_id
  JOIN workflow_dags remainder ON remainder.workspace_id=c.workspace_id AND remainder.id=c.graph_id
   AND remainder.sample_continuation_id=c.id
  WHERE r.workspace_id=wid AND r.job_id=scope AND c.document#>>'{Source,SampleCycle}'=cycle::text);
$$;

CREATE FUNCTION workflow_require_sample_wait() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE opened timestamptz; deadline timestamptz;
BEGIN
 SELECT w.opened_at,w.expires_at INTO opened,deadline
 FROM workflow_storyboard_releases r
 JOIN workflow_dags sample ON sample.workspace_id=r.workspace_id AND sample.id=NEW.sample_graph_id
  AND sample.root_job_id=r.job_id AND sample.run_id=r.run_id
 JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.id=r.video_task_id AND t.project_id=r.project_id
 JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id
  AND w.scope_id=t.execution_scope_id AND w.cycle=t.execution_cycle AND w.task_revision=t.outcome_revision AND w.task_status=t.status
 WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.release_id AND t.status='running' AND w.kind='sample'
  AND w.scope_id=r.job_id AND w.cycle=sample.current_cycle AND w.cycle::text=NEW.document#>>'{Source,SampleCycle}'
 FOR UPDATE OF t;
 IF NOT FOUND OR NEW.created_at<opened OR NEW.created_at>=deadline OR clock_timestamp()>=deadline THEN
  RAISE EXCEPTION 'WORKFLOW_SAMPLE_CONTINUATION_WAIT_CLOSED';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_sample_continuation_wait BEFORE INSERT ON workflow_sample_continuations
 FOR EACH ROW EXECUTE FUNCTION workflow_require_sample_wait();
CREATE CONSTRAINT TRIGGER workflow_sample_continuation_wait_recheck AFTER INSERT ON workflow_sample_continuations
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_require_sample_wait();

CREATE OR REPLACE FUNCTION creation_task_wait_expiry_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_waits w JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
  WHERE w.id=NEW.wait_id AND w.workspace_id=NEW.workspace_id AND w.video_task_id=NEW.video_task_id
  AND w.scope_id IS NOT DISTINCT FROM NEW.scope_id AND w.cycle=NEW.cycle AND w.task_revision+1=NEW.revision
  AND (w.kind<>'sample' OR NOT workflow_sample_wait_continued(w.workspace_id,w.scope_id,w.cycle))
  AND w.task_status=NEW.previous_status AND NEW.recorded_at>=w.expires_at AND t.outcome_revision=NEW.revision
  AND t.status=NEW.status AND t.execution_scope_id IS NOT DISTINCT FROM NEW.scope_id AND t.execution_cycle=NEW.cycle) THEN
  RAISE EXCEPTION 'TASK_WAIT_EXPIRY_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION creation_task_wait_reminder_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_waits w JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
  WHERE w.id=NEW.wait_id AND t.outcome_revision=w.task_revision AND t.status=w.task_status AND t.execution_cycle=w.cycle
   AND (w.kind<>'sample' OR NOT workflow_sample_wait_continued(w.workspace_id,w.scope_id,w.cycle))
   AND t.execution_scope_id IS NOT DISTINCT FROM w.scope_id AND NEW.occurred_at>=w.remind_at AND NEW.occurred_at<w.expires_at) THEN
  RAISE EXCEPTION 'TASK_WAIT_REMINDER_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION creation_lock_wait_reminder(wid uuid,eid uuid) RETURNS SETOF creation_notification_source_facts LANGUAGE sql AS $$
 SELECT w.workspace_id,w.id,w.video_task_id,t.project_id,r.created_by,w.scope_id,w.task_revision,w.cycle,w.task_status,m.occurred_at,
  (t.outcome_revision=w.task_revision AND t.status=w.task_status AND t.execution_cycle=w.cycle AND t.execution_scope_id IS NOT DISTINCT FROM w.scope_id
   AND (w.kind<>'sample' OR NOT workflow_sample_wait_continued(w.workspace_id,w.scope_id,w.cycle))),''::text
 FROM creation_task_wait_reminders m JOIN creation_task_waits w ON w.id=m.wait_id
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE w.workspace_id=wid AND w.id=eid AND r.created_by IS NOT NULL
 FOR SHARE OF t
$$;
