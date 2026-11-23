-- Local business control is distinct from native, job and media technical facts.
ALTER TABLE creation_task_outcome_events ADD COLUMN control_source_id uuid REFERENCES ai_execution_control_outbox(event_id);
ALTER TABLE creation_task_outcome_events ADD COLUMN control_kind text NOT NULL DEFAULT '';
ALTER TABLE creation_task_outcome_events ADD CONSTRAINT creation_task_control_event_shape CHECK((control_source_id IS NULL AND control_kind='') OR (control_source_id IS NOT NULL AND control_kind IN ('business_timeout','cancel_requested','canceled','queue_expired','attempt_limit','risk_closed','scope_closed')));
CREATE TABLE creation_task_control_receipts(
 source_event_id uuid PRIMARY KEY REFERENCES ai_execution_control_outbox(event_id),
 workspace_id uuid NOT NULL,video_task_id uuid NOT NULL,scope_id uuid NOT NULL,
 source_cycle bigint NOT NULL CHECK(source_cycle>=0),cycle bigint NOT NULL CHECK(cycle>=source_cycle),
 kind text NOT NULL CHECK(kind IN ('business_timeout','cancel_requested','canceled','queue_expired','attempt_limit','risk_closed','scope_closed')),
 occurred_at timestamptz NOT NULL,recorded_at timestamptz NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('applied','stale','ignored')),
 outcome_event_id uuid REFERENCES creation_task_outcome_events(id) DEFERRABLE INITIALLY DEFERRED,
 UNIQUE(workspace_id,source_event_id),CHECK((outcome='applied')=(outcome_event_id IS NOT NULL)),
 FOREIGN KEY(workspace_id,video_task_id,scope_id) REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id)
);
CREATE INDEX creation_control_scope_closed ON creation_task_control_receipts(workspace_id,scope_id) WHERE outcome='applied' AND kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed');
CREATE FUNCTION creation_task_control_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_root uuid;source_cycle bigint;t creation_video_tasks;e creation_task_outcome_events;
BEGIN
 SELECT COALESCE(g.root_job_id,j.id),COALESCE(n.cycle,0) INTO source_root,source_cycle
 FROM ai_execution_control_outbox o JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
 JOIN workflow_jobs j ON j.workspace_id=a.workspace_id AND j.id=a.job_id AND j.run_id=a.run_id
 JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id
 LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=j.workspace_id AND n.job_id=j.id AND n.reused_result_id IS NULL
 LEFT JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
 WHERE o.event_id=NEW.source_event_id AND o.workspace_id=NEW.workspace_id AND o.kind=NEW.kind AND o.occurred_at=NEW.occurred_at
 AND a.attempt_number=1 AND r.video_task_id=NEW.video_task_id AND r.workflow_type='marketing_video';
 IF NOT FOUND OR source_root<>NEW.scope_id OR source_cycle<>NEW.source_cycle THEN RAISE EXCEPTION 'TASK_CONTROL_SOURCE_INVALID';END IF;
 SELECT * INTO STRICT t FROM creation_video_tasks WHERE workspace_id=NEW.workspace_id AND id=NEW.video_task_id;
 IF NEW.outcome='stale' AND t.execution_scope_id IS NOT DISTINCT FROM NEW.scope_id THEN RAISE EXCEPTION 'TASK_CONTROL_STALE_INVALID';END IF;
 IF NEW.outcome='applied' THEN
  SELECT * INTO STRICT e FROM creation_task_outcome_events WHERE id=NEW.outcome_event_id;
  IF e.workspace_id<>NEW.workspace_id OR e.video_task_id<>NEW.video_task_id OR e.scope_id<>NEW.scope_id OR e.cycle<>NEW.cycle
   OR e.control_source_id<>NEW.source_event_id OR e.control_kind<>NEW.kind OR t.execution_scope_id IS DISTINCT FROM NEW.scope_id
   OR NEW.cycle<>COALESCE((SELECT current_cycle FROM workflow_dags WHERE workspace_id=NEW.workspace_id AND root_job_id=NEW.scope_id),0)
   OR (NEW.kind='canceled' AND e.status<>'canceled')
   OR (NEW.kind IN ('queue_expired','attempt_limit','risk_closed','scope_closed') AND e.status<>'failed')
   OR (NEW.kind IN ('business_timeout','cancel_requested') AND (e.status NOT IN ('queued','running','awaiting_input') OR (NEW.source_cycle<>NEW.cycle AND NOT(NEW.source_cycle=0 AND NEW.cycle=1))))
  THEN RAISE EXCEPTION 'TASK_CONTROL_OUTCOME_INVALID';END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_task_control_source AFTER INSERT ON creation_task_control_receipts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_task_control_source_guard();
CREATE FUNCTION creation_task_control_event_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.control_source_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM creation_task_control_receipts r WHERE r.source_event_id=NEW.control_source_id AND r.outcome='applied' AND r.outcome_event_id=NEW.id AND r.workspace_id=NEW.workspace_id AND r.video_task_id=NEW.video_task_id AND r.scope_id=NEW.scope_id AND r.cycle=NEW.cycle AND r.kind=NEW.control_kind) THEN RAISE EXCEPTION 'TASK_CONTROL_RECEIPT_MISSING';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_task_control_event_complete AFTER INSERT ON creation_task_outcome_events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_task_control_event_complete();
CREATE TRIGGER creation_task_control_immutable BEFORE UPDATE OR DELETE ON creation_task_control_receipts FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER creation_task_control_no_truncate BEFORE TRUNCATE ON creation_task_control_receipts FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact();

-- Closed original roots cannot be reopened by an ordinary recovery cycle.
CREATE FUNCTION creation_task_control_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.execution_scope_id=NEW.execution_scope_id AND NEW.status NOT IN ('failed','canceled') AND EXISTS(SELECT 1 FROM creation_task_control_receipts r WHERE r.workspace_id=OLD.workspace_id AND r.video_task_id=OLD.id AND r.scope_id=OLD.execution_scope_id AND r.outcome='applied' AND r.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')) THEN RAISE EXCEPTION 'TASK_CONTROL_SCOPE_CLOSED';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_task_control_projection BEFORE UPDATE ON creation_video_tasks FOR EACH ROW EXECUTE FUNCTION creation_task_control_projection_guard();

CREATE TABLE billing_control_frontier_closures(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,unit_id uuid NOT NULL,line_key text NOT NULL,
 capability_code text NOT NULL,source_event_id uuid NOT NULL REFERENCES ai_execution_control_outbox(event_id),
 video_task_id uuid NOT NULL,scope_id uuid NOT NULL,cycle bigint NOT NULL CHECK(cycle>=0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(workspace_id,unit_id,line_key,source_event_id),
 FOREIGN KEY(workspace_id,unit_id,line_key,id) REFERENCES billing_settlement_actions(workspace_id,unit_id,line_key,id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(workspace_id,video_task_id,scope_id) REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id)
);
CREATE FUNCTION billing_control_frontier_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_control_receipts c JOIN creation_task_execution_scopes x ON x.workspace_id=c.workspace_id AND x.root_job_id=c.scope_id
  JOIN ai_execution_control_outbox o ON o.event_id=c.source_event_id JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  JOIN billing_units u ON u.workspace_id=a.workspace_id AND u.id=a.billing_unit_id
  JOIN billing_settlement_actions b ON b.workspace_id=u.workspace_id AND b.unit_id=u.id AND b.id=NEW.id
  WHERE c.source_event_id=NEW.source_event_id AND c.workspace_id=NEW.workspace_id AND c.video_task_id=NEW.video_task_id AND c.scope_id=NEW.scope_id AND c.cycle=NEW.cycle AND c.outcome='applied'
  AND c.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed') AND x.phase='preview'
  AND a.attempt_number=1 AND a.billing_unit_id=NEW.unit_id AND a.capability_code IN ('script.generate','image.generate')
  AND ((a.capability_code='script.generate' AND NEW.capability_code IN ('image.generate','video.image_to_video')) OR (a.capability_code='image.generate' AND NEW.capability_code='video.image_to_video'))
  AND b.line_key=NEW.line_key AND b.kind='close' AND b.charged=0 AND b.document->'Fact'->>'ProofID'=NEW.id::text
  AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') l WHERE l->>'key'=NEW.line_key AND l->>'capabilityCode'=NEW.capability_code)
 ) OR EXISTS(SELECT 1 FROM ai_attempts a WHERE a.workspace_id=NEW.workspace_id AND a.billing_unit_id=NEW.unit_id AND a.capability_code=NEW.capability_code)
 OR EXISTS(SELECT 1 FROM billing_pending_delivery_units p WHERE p.workspace_id=NEW.workspace_id AND p.unit_id=NEW.unit_id AND p.line_key=NEW.line_key AND p.state='pending')
 OR EXISTS(SELECT 1 FROM billing_settlement_actions b WHERE b.workspace_id=NEW.workspace_id AND b.unit_id=NEW.unit_id AND b.line_key=NEW.line_key AND b.id<>NEW.id)
 THEN RAISE EXCEPTION 'BILLING_CONTROL_FRONTIER_SOURCE_INVALID';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_control_frontier_source AFTER INSERT ON billing_control_frontier_closures DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_control_frontier_guard();
CREATE TRIGGER billing_control_frontier_immutable BEFORE UPDATE OR DELETE ON billing_control_frontier_closures FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_control_frontier_no_truncate BEFORE TRUNCATE ON billing_control_frontier_closures FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();

-- Existing owner outcome notifications also explain nonterminal control signals.
CREATE OR REPLACE VIEW creation_notification_source_facts AS
 SELECT DISTINCT e.workspace_id,e.id AS event_id,e.video_task_id,t.project_id,r.created_by AS recipient_id,
 e.scope_id,e.revision,e.cycle,e.status,o.occurred_at,
 (t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle AND t.outcome_revision=e.revision AND t.status=e.status) AS is_current,e.control_kind
 FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
 WHERE r.created_by IS NOT NULL AND (e.status IN ('succeeded','awaiting_input','awaiting_confirmation','failed') OR e.control_kind<>'');
ALTER TABLE ops_notification_receipts DROP CONSTRAINT ops_notification_receipts_kind_check;
ALTER TABLE ops_notification_receipts ADD CONSTRAINT ops_notification_receipts_kind_check CHECK(kind IN ('completed','needs_input','failed','delayed','cancel_requested','closed'));
CREATE OR REPLACE FUNCTION ops_notification_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source creation_notification_source_facts;expected text;
BEGIN
 SELECT * INTO source FROM creation_lock_notification_source(NEW.workspace_id,NEW.event_id);
 expected:=CASE WHEN source.control_kind='business_timeout' THEN 'delayed' WHEN source.control_kind='cancel_requested' THEN 'cancel_requested' WHEN source.control_kind<>'' THEN 'closed' ELSE CASE source.status WHEN 'succeeded' THEN 'completed' WHEN 'failed' THEN 'failed' ELSE 'needs_input' END END;
 IF NOT FOUND OR source.recipient_id<>NEW.recipient_id OR source.video_task_id<>NEW.video_task_id OR source.project_id<>NEW.project_id OR source.scope_id<>NEW.scope_id OR source.revision<>NEW.revision OR source.cycle<>NEW.cycle OR source.occurred_at<>NEW.occurred_at OR NEW.kind<>expected OR NEW.outcome<>(CASE WHEN source.is_current THEN 'delivered' ELSE 'stale' END) THEN RAISE EXCEPTION 'OPS_NOTIFICATION_SOURCE_MISMATCH';END IF;
 RETURN NEW;
END $$;
