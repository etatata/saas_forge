CREATE TABLE billing_task_wait_releases (
 action_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 expiry_event_id uuid NOT NULL REFERENCES creation_task_outcome_events(id),
 budget_id uuid NOT NULL,
 unit_id uuid NOT NULL,
 line_key text NOT NULL,
 UNIQUE(workspace_id,expiry_event_id,budget_id,line_key),
 FOREIGN KEY(workspace_id,budget_id) REFERENCES billing_marketing_budgets(workspace_id,id),
 FOREIGN KEY(workspace_id,unit_id,line_key,action_id) REFERENCES billing_settlement_actions(workspace_id,unit_id,line_key,id)
);

CREATE FUNCTION billing_task_wait_release_action_id(expiry uuid,line text) RETURNS uuid LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT left(encode(sha256(convert_to('task-wait-expiry:'||expiry::text||':'||line,'UTF8')),'hex'),32)::uuid
$$;

CREATE FUNCTION billing_task_wait_release_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_outcome_events e JOIN creation_task_outcome_outbox o ON o.event_id=e.id
  JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
  JOIN workflow_runs r ON r.workspace_id=s.workspace_id AND r.id=s.run_id
  JOIN billing_marketing_budgets b ON b.workspace_id=e.workspace_id AND b.video_task_id=e.video_task_id AND b.base_unit_id=r.billing_unit_id
  JOIN billing_settlement_actions a ON a.workspace_id=b.workspace_id AND a.unit_id=b.base_unit_id AND a.id=NEW.action_id AND a.line_key=NEW.line_key
  WHERE e.workspace_id=NEW.workspace_id AND e.id=NEW.expiry_event_id AND e.wait_id IS NOT NULL AND e.status='user_not_continued'
   AND b.id=NEW.budget_id AND b.base_unit_id=NEW.unit_id AND a.kind='close' AND a.document->'Fact'->>'Reason'='unused'
   AND a.document->'Fact'->>'ProofID'=a.id::text AND a.id=billing_task_wait_release_action_id(e.id,NEW.line_key)) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_release_source BEFORE INSERT ON billing_task_wait_releases FOR EACH ROW EXECUTE FUNCTION billing_task_wait_release_source();
CREATE TRIGGER task_wait_release_immutable BEFORE UPDATE OR DELETE ON billing_task_wait_releases FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER task_wait_release_no_truncate BEFORE TRUNCATE ON billing_task_wait_releases FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();

-- A recovery draft needs a dedicated execution authorization transaction.
-- The historical generic reservation path must not consume it independently.
CREATE FUNCTION billing_recovery_draft_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM billing_units u WHERE u.workspace_id=NEW.workspace_id AND u.id=NEW.billing_unit_id AND u.scope->>'kind'='marketing_wait_recovery') THEN
  RAISE EXCEPTION 'BILLING_RECOVERY_EXECUTION_REQUIRED';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_recovery_reservation BEFORE INSERT ON billing_reservations FOR EACH ROW EXECUTE FUNCTION billing_recovery_draft_reservation_guard();
