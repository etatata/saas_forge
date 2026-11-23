-- Source-exact local dispositions never rewrite native results or cost holds.
CREATE TABLE ai_execution_control_consumptions (
 workspace_id uuid NOT NULL,attempt_id uuid NOT NULL,event_id uuid NOT NULL,
 consumer text NOT NULL CHECK(consumer='m1-credits-closure-v1'),
 unit_id uuid NOT NULL,line_key text NOT NULL,effect_id uuid NOT NULL,
 consumed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(event_id,consumer),CHECK(effect_id=event_id),
 FOREIGN KEY(event_id) REFERENCES ai_execution_control_outbox(event_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id),
 FOREIGN KEY(workspace_id,unit_id,line_key,effect_id) REFERENCES billing_settlement_actions(workspace_id,unit_id,line_key,id) DEFERRABLE INITIALLY DEFERRED
);
CREATE FUNCTION ai_control_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM ai_execution_control_outbox o
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.id=a.run_id
  JOIN billing_marketing_budgets b ON b.workspace_id=r.workspace_id AND b.video_task_id=r.video_task_id AND b.base_unit_id=a.billing_unit_id
  JOIN billing_settlement_actions s ON s.workspace_id=a.workspace_id AND s.unit_id=a.billing_unit_id AND s.id=NEW.effect_id
  JOIN billing_units u ON u.workspace_id=s.workspace_id AND u.id=s.unit_id
  WHERE o.event_id=NEW.event_id AND o.workspace_id=NEW.workspace_id AND o.attempt_id=NEW.attempt_id
  AND a.attempt_number=1 AND a.billing_unit_id=NEW.unit_id AND r.workflow_type='marketing_video'
  AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')
  AND s.line_key=NEW.line_key AND s.kind='close' AND s.charged=0 AND s.document->'Fact'->>'ProofID'=o.event_id::text
  AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') x WHERE x->>'key'=s.line_key AND x->>'capabilityCode'=a.capability_code)
 ) THEN RAISE EXCEPTION 'AI_CONTROL_CONSUMPTION_SOURCE_INVALID'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ai_control_consumption_source AFTER INSERT ON ai_execution_control_consumptions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ai_control_consumption_guard();
CREATE TRIGGER ai_control_consumption_immutable BEFORE UPDATE OR DELETE ON ai_execution_control_consumptions FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_control_consumption_no_truncate BEFORE TRUNCATE ON ai_execution_control_consumptions FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();

ALTER TABLE creation_stage_consumptions ADD COLUMN outcome text NOT NULL DEFAULT 'settled' CHECK(outcome IN ('settled','control_closed'));
ALTER TABLE creation_stage_consumptions ADD COLUMN control_event_id uuid REFERENCES ai_execution_control_outbox(event_id);
ALTER TABLE creation_stage_consumptions ADD CONSTRAINT creation_stage_consumption_disposition CHECK((outcome='settled' AND control_event_id IS NULL) OR (outcome='control_closed' AND control_event_id IS NOT NULL));
CREATE FUNCTION creation_stage_suppression_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.outcome='control_closed' AND NOT EXISTS(
  SELECT 1 FROM creation_stage_outputs s JOIN ai_attempts original ON original.workspace_id=s.workspace_id AND original.id=s.attempt_id
  JOIN ai_execution_control_outbox o ON o.event_id=NEW.control_event_id
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  WHERE s.workspace_id=NEW.workspace_id AND s.id=NEW.output_id AND a.workspace_id=s.workspace_id
  AND a.billing_unit_id=original.billing_unit_id AND a.capability_code=original.capability_code AND a.attempt_number=1
  AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')
  AND NOT EXISTS(SELECT 1 FROM billing_settlement_actions b WHERE b.workspace_id=NEW.workspace_id AND b.id=NEW.result_id AND b.kind='complete')
 ) THEN RAISE EXCEPTION 'CREATION_STAGE_SUPPRESSION_SOURCE_INVALID'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_stage_suppression_source BEFORE INSERT ON creation_stage_consumptions FOR EACH ROW EXECUTE FUNCTION creation_stage_suppression_guard();
