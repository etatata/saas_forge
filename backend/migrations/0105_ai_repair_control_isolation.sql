-- Repair closures have business effects only inside their authorized child run.
-- Original charging-line receipts continue to require a quote-funded source.
CREATE OR REPLACE FUNCTION ai_control_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM ai_execution_control_outbox o
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.id=a.run_id
  JOIN billing_marketing_budgets b ON b.workspace_id=r.workspace_id AND b.video_task_id=r.video_task_id AND b.base_unit_id=a.billing_unit_id
  JOIN billing_settlement_actions s ON s.workspace_id=a.workspace_id AND s.unit_id=a.billing_unit_id AND s.id=NEW.effect_id
  JOIN billing_units u ON u.workspace_id=s.workspace_id AND u.id=s.unit_id
  WHERE o.event_id=NEW.event_id AND o.workspace_id=NEW.workspace_id AND o.attempt_id=NEW.attempt_id
  AND a.attempt_number=1 AND a.billing_unit_id=NEW.unit_id AND r.workflow_type='marketing_video' AND r.funding_kind='quote'
  AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')
  AND s.line_key=NEW.line_key AND s.kind='close' AND s.charged=0 AND s.document->'Fact'->>'ProofID'=o.event_id::text
  AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') x WHERE x->>'key'=s.line_key AND x->>'capabilityCode'=a.capability_code)
 ) THEN RAISE EXCEPTION 'AI_CONTROL_CONSUMPTION_SOURCE_INVALID'; END IF;
 RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION creation_stage_suppression_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.outcome='control_closed' AND NOT EXISTS(
  SELECT 1 FROM creation_stage_outputs s JOIN ai_attempts original ON original.workspace_id=s.workspace_id AND original.id=s.attempt_id
  JOIN workflow_runs target_run ON target_run.workspace_id=original.workspace_id AND target_run.id=original.run_id
  JOIN ai_execution_control_outbox o ON o.event_id=NEW.control_event_id
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  JOIN workflow_runs source_run ON source_run.workspace_id=a.workspace_id AND source_run.id=a.run_id
  WHERE s.workspace_id=NEW.workspace_id AND s.id=NEW.output_id AND a.workspace_id=s.workspace_id
  AND a.billing_unit_id=original.billing_unit_id AND a.capability_code=original.capability_code AND a.attempt_number=1
  AND source_run.funding_kind=target_run.funding_kind
  AND (target_run.funding_kind='quote' OR (source_run.id=target_run.id AND source_run.repair_id=target_run.repair_id))
  AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')
  AND NOT EXISTS(SELECT 1 FROM billing_settlement_actions b WHERE b.workspace_id=NEW.workspace_id AND b.id=NEW.result_id AND b.kind='complete')
 ) THEN RAISE EXCEPTION 'CREATION_STAGE_SUPPRESSION_SOURCE_INVALID'; END IF;
 RETURN NEW;
END $$;
