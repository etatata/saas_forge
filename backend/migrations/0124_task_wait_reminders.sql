CREATE TABLE creation_task_wait_reminders (
 wait_id uuid PRIMARY KEY REFERENCES creation_task_waits(id),
 occurred_at timestamptz NOT NULL
);
CREATE FUNCTION creation_task_wait_reminder_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_waits w JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
  WHERE w.id=NEW.wait_id AND t.outcome_revision=w.task_revision AND t.status=w.task_status AND t.execution_cycle=w.cycle
   AND t.execution_scope_id IS NOT DISTINCT FROM w.scope_id AND NEW.occurred_at>=w.remind_at AND NEW.occurred_at<w.expires_at) THEN
  RAISE EXCEPTION 'TASK_WAIT_REMINDER_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_reminder_source BEFORE INSERT ON creation_task_wait_reminders FOR EACH ROW EXECUTE FUNCTION creation_task_wait_reminder_source();
CREATE TRIGGER task_wait_reminder_immutable BEFORE UPDATE OR DELETE ON creation_task_wait_reminders FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER task_wait_reminder_no_truncate BEFORE TRUNCATE ON creation_task_wait_reminders FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE INDEX creation_task_wait_reminder_due ON creation_task_waits(remind_at,id);

CREATE FUNCTION creation_lock_wait_reminder(wid uuid,eid uuid) RETURNS SETOF creation_notification_source_facts LANGUAGE sql AS $$
 SELECT w.workspace_id,w.id,w.video_task_id,t.project_id,r.created_by,w.scope_id,w.task_revision,w.cycle,w.task_status,m.occurred_at,
  (t.outcome_revision=w.task_revision AND t.status=w.task_status AND t.execution_cycle=w.cycle AND t.execution_scope_id IS NOT DISTINCT FROM w.scope_id),''::text
 FROM creation_task_wait_reminders m JOIN creation_task_waits w ON w.id=m.wait_id
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE w.workspace_id=wid AND w.id=eid AND r.created_by IS NOT NULL
 FOR SHARE OF t
$$;

ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_source_kind_check;
ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_kind_check;
ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_event_id_fkey;
ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_revision_check;
ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_check;
ALTER TABLE ops_notification_receipts ALTER COLUMN scope_id DROP NOT NULL;
ALTER TABLE ops_notification_receipts ADD COLUMN outcome_event_id uuid GENERATED ALWAYS AS
 (CASE WHEN source_kind='task_outcome' THEN event_id END) STORED REFERENCES creation_task_outcome_events(id);
ALTER TABLE ops_notification_receipts ADD COLUMN wait_reminder_id uuid GENERATED ALWAYS AS
 (CASE WHEN source_kind='task_wait_reminder' THEN event_id END) STORED REFERENCES creation_task_wait_reminders(wait_id);
ALTER TABLE ops_notification_receipts ADD CONSTRAINT ops_notification_source_kind CHECK(
 (source_kind='task_outcome' AND scope_id IS NOT NULL AND revision>0 AND kind IN ('completed','needs_input','failed','delayed','cancel_requested','closed'))
 OR (source_kind='task_wait_reminder' AND kind='wait_reminder' AND revision>=0 AND (scope_id IS NOT NULL OR cycle=0))
);
ALTER TABLE ops_notification_receipts ADD CONSTRAINT ops_notification_document_source CHECK(COALESCE(
 document->>'id'=id::text AND document->>'outcome'=outcome AND (document->>'recordedAt')::timestamptz=recorded_at
 AND document->'source'->>'workspaceId'=workspace_id::text AND document->'source'->>'recipientId'=recipient_id::text
 AND document->'source'->>'sourceKind'=source_kind AND document->'source'->>'eventId'=event_id::text AND document->'source'->>'taskId'=video_task_id::text
 AND document->'source'->>'projectId'=project_id::text AND document->'source'->>'scopeId'=COALESCE(scope_id::text,'')
 AND (document->'source'->>'revision')::bigint=revision AND (document->'source'->>'cycle')::bigint=cycle
 AND document->'source'->>'kind'=kind AND (document->'source'->>'occurredAt')::timestamptz=occurred_at,false));

CREATE OR REPLACE FUNCTION ops_notification_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source creation_notification_source_facts;expected text;
BEGIN
 IF NEW.source_kind='task_wait_reminder' THEN
  SELECT * INTO source FROM creation_lock_wait_reminder(NEW.workspace_id,NEW.event_id);
  expected:='wait_reminder';
 ELSE
  SELECT * INTO source FROM creation_lock_notification_source(NEW.workspace_id,NEW.event_id);
  expected:=CASE WHEN source.control_kind='business_timeout' THEN 'delayed' WHEN source.control_kind='cancel_requested' THEN 'cancel_requested' WHEN source.control_kind<>'' THEN 'closed' ELSE CASE source.status WHEN 'succeeded' THEN 'completed' WHEN 'failed' THEN 'failed' ELSE 'needs_input' END END;
 END IF;
 IF NOT FOUND OR source.recipient_id<>NEW.recipient_id OR source.video_task_id<>NEW.video_task_id OR source.project_id<>NEW.project_id OR source.scope_id IS DISTINCT FROM NEW.scope_id OR source.revision<>NEW.revision OR source.cycle<>NEW.cycle OR source.occurred_at<>NEW.occurred_at OR NEW.kind<>expected OR NEW.outcome<>(CASE WHEN source.is_current THEN 'delivered' ELSE 'stale' END) THEN RAISE EXCEPTION 'OPS_NOTIFICATION_SOURCE_MISMATCH';END IF;
 RETURN NEW;
END $$;

CREATE FUNCTION creation_task_wait_reminder_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM ops_notification_receipts n WHERE n.wait_reminder_id=NEW.wait_id AND n.outcome='delivered') THEN
  RAISE EXCEPTION 'TASK_WAIT_REMINDER_RECEIPT_MISSING';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_reminder_complete AFTER INSERT ON creation_task_wait_reminders
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_task_wait_reminder_complete();
