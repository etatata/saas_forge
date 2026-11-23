CREATE TABLE ops_notification_receipts (
 id uuid PRIMARY KEY,
 -- The immutable owner event and source trigger prove these exact identities
 -- transitively. Direct workspace/account FKs would take upper-level locks
 -- after the task lock and deadlock with authorized task recovery.
 workspace_id uuid NOT NULL,
 recipient_id uuid NOT NULL,
 source_kind text NOT NULL CHECK(source_kind='task_outcome'),
 event_id uuid NOT NULL REFERENCES creation_task_outcome_events(id),
 video_task_id uuid NOT NULL, project_id uuid NOT NULL, scope_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0), cycle bigint NOT NULL CHECK(cycle>=0),
 kind text NOT NULL CHECK(kind IN ('completed','needs_input','failed')),
 occurred_at timestamptz NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('delivered','stale')),
 recorded_at timestamptz NOT NULL, document jsonb NOT NULL,
 UNIQUE(recipient_id,source_kind,event_id), UNIQUE(workspace_id,recipient_id,id),
 CHECK(COALESCE(document->>'id'=id::text AND document->>'outcome'=outcome
  AND (document->>'recordedAt')::timestamptz=recorded_at
  AND document->'source'->>'workspaceId'=workspace_id::text AND document->'source'->>'recipientId'=recipient_id::text
  AND document->'source'->>'sourceKind'=source_kind AND document->'source'->>'eventId'=event_id::text
  AND document->'source'->>'taskId'=video_task_id::text AND document->'source'->>'projectId'=project_id::text
  AND document->'source'->>'scopeId'=scope_id::text AND (document->'source'->>'revision')::bigint=revision
  AND (document->'source'->>'cycle')::bigint=cycle AND document->'source'->>'kind'=kind
  AND (document->'source'->>'occurredAt')::timestamptz=occurred_at,false)),
 CHECK(document-ARRAY['id','source','outcome','recordedAt']='{}'::jsonb
  AND (document->'source')-ARRAY['workspaceId','recipientId','sourceKind','eventId','taskId','projectId','scopeId','revision','cycle','kind','occurredAt']='{}'::jsonb)
);
CREATE INDEX ops_notification_inbox ON ops_notification_receipts(workspace_id,recipient_id,recorded_at DESC,id DESC) WHERE outcome='delivered';
CREATE FUNCTION ops_notification_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source creation_notification_source_facts;
BEGIN
 SELECT * INTO source FROM creation_lock_notification_source(NEW.workspace_id,NEW.event_id);
 IF NOT FOUND OR source.recipient_id<>NEW.recipient_id OR source.video_task_id<>NEW.video_task_id
  OR source.project_id<>NEW.project_id OR source.scope_id<>NEW.scope_id OR source.revision<>NEW.revision
  OR source.cycle<>NEW.cycle OR source.occurred_at<>NEW.occurred_at
  OR NEW.kind<>(CASE source.status WHEN 'succeeded' THEN 'completed' WHEN 'failed' THEN 'failed' ELSE 'needs_input' END)
  OR NEW.outcome<>(CASE WHEN source.is_current THEN 'delivered' ELSE 'stale' END)
 THEN RAISE EXCEPTION 'OPS_NOTIFICATION_SOURCE_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_notification_source BEFORE INSERT ON ops_notification_receipts FOR EACH ROW EXECUTE FUNCTION ops_notification_source();
CREATE TRIGGER ops_notification_receipt_immutable BEFORE UPDATE OR DELETE ON ops_notification_receipts FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_notification_receipt_no_truncate BEFORE TRUNCATE ON ops_notification_receipts FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();

CREATE TABLE ops_notification_reads (
 notification_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,recipient_id uuid NOT NULL,read_at timestamptz NOT NULL,
 FOREIGN KEY(workspace_id,recipient_id,notification_id) REFERENCES ops_notification_receipts(workspace_id,recipient_id,id)
);
CREATE FUNCTION ops_notification_read_source() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF NOT EXISTS(SELECT 1 FROM ops_notification_receipts WHERE id=NEW.notification_id AND workspace_id=NEW.workspace_id
  AND recipient_id=NEW.recipient_id AND outcome='delivered')
 THEN RAISE EXCEPTION 'OPS_NOTIFICATION_NOT_VISIBLE'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_notification_read_source BEFORE INSERT ON ops_notification_reads FOR EACH ROW EXECUTE FUNCTION ops_notification_read_source();
CREATE TRIGGER ops_notification_read_immutable BEFORE UPDATE OR DELETE ON ops_notification_reads FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_notification_read_no_truncate BEFORE TRUNCATE ON ops_notification_reads FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
