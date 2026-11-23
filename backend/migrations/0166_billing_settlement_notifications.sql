-- Billing pending settlement facts are projected into ops without copying
-- amounts or changing settlement state. The event id is the immutable
-- pending-delivery identity and becomes stale once billing resolves it.
CREATE VIEW billing_notification_source_facts AS
 SELECT p.workspace_id,p.id AS event_id,t.id AS video_task_id,t.project_id,r.created_by AS recipient_id,
        p.created_at AS occurred_at,(p.state='pending') AS is_current
 FROM billing_pending_delivery_units p
 JOIN workflow_runs w ON w.workspace_id=p.workspace_id AND w.billing_unit_id=p.unit_id
 JOIN creation_video_tasks t ON t.workspace_id=w.workspace_id AND t.id=w.video_task_id
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE r.created_by IS NOT NULL;

CREATE FUNCTION billing_lock_notification_source(wid uuid,event uuid)
 RETURNS TABLE(workspace_id uuid,event_id uuid,video_task_id uuid,project_id uuid,recipient_id uuid,scope_id uuid,revision bigint,cycle bigint,status text,control_kind text,occurred_at timestamptz,is_current boolean)
 LANGUAGE plpgsql AS $$
BEGIN
 PERFORM p.id FROM billing_pending_delivery_units p WHERE p.workspace_id=wid AND p.id=event FOR SHARE;
 IF NOT FOUND THEN RETURN; END IF;
 RETURN QUERY SELECT f.workspace_id,f.event_id,f.video_task_id,f.project_id,f.recipient_id,NULL::uuid,0::bigint,0::bigint,''::text,''::text,f.occurred_at,f.is_current
 FROM billing_notification_source_facts f WHERE f.workspace_id=wid AND f.event_id=event;
END $$;

ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_source_kind;
ALTER TABLE ops_notification_receipts ADD CONSTRAINT ops_notification_source_kind CHECK(
 (source_kind='task_outcome' AND scope_id IS NOT NULL AND revision>0 AND kind IN ('completed','needs_input','failed','delayed','cancel_requested','closed'))
 OR (source_kind='task_wait_reminder' AND kind='wait_reminder' AND revision>=0 AND (scope_id IS NOT NULL OR cycle=0))
 OR (source_kind='billing_settlement' AND scope_id IS NULL AND revision=0 AND cycle=0 AND kind='fee_anomaly')
);

CREATE OR REPLACE FUNCTION ops_notification_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source record;expected text;
BEGIN
 IF NEW.source_kind='task_wait_reminder' THEN
  SELECT * INTO source FROM creation_lock_wait_reminder(NEW.workspace_id,NEW.event_id); expected:='wait_reminder';
 ELSIF NEW.source_kind='billing_settlement' THEN
  SELECT * INTO source FROM billing_lock_notification_source(NEW.workspace_id,NEW.event_id); expected:='fee_anomaly';
 ELSE
  SELECT * INTO source FROM creation_lock_notification_source(NEW.workspace_id,NEW.event_id);
  expected:=CASE WHEN source.control_kind='business_timeout' THEN 'delayed' WHEN source.control_kind='cancel_requested' THEN 'cancel_requested' WHEN source.control_kind<>'' THEN 'closed' ELSE CASE source.status WHEN 'succeeded' THEN 'completed' WHEN 'failed' THEN 'failed' ELSE 'needs_input' END END;
 END IF;
 IF NOT FOUND OR source.recipient_id<>NEW.recipient_id OR source.video_task_id<>NEW.video_task_id OR source.project_id<>NEW.project_id OR COALESCE(source.scope_id::text,'')<>COALESCE(NEW.scope_id::text,'') OR source.revision<>NEW.revision OR source.cycle<>NEW.cycle OR source.occurred_at<>NEW.occurred_at OR NEW.kind<>expected OR NEW.outcome<>(CASE WHEN source.is_current THEN 'delivered' ELSE 'stale' END) THEN RAISE EXCEPTION 'OPS_NOTIFICATION_SOURCE_MISMATCH';END IF;
 RETURN NEW;
END $$;
