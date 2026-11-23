ALTER TABLE billing_marketing_preview_regenerations
 ADD COLUMN funding_unit_id uuid, ADD COLUMN expiry_event_id uuid REFERENCES creation_task_outcome_events(id),
 ADD FOREIGN KEY(workspace_id,funding_unit_id) REFERENCES billing_units(workspace_id,id),
 ADD UNIQUE(workspace_id,funding_unit_id),
 ADD CHECK(expiry_event_id IS NULL OR (funding_unit_id IS NOT NULL AND kind='keyframe'));

ALTER TABLE workflow_jobs DROP CONSTRAINT workflow_jobs_command_shape,
 ADD CONSTRAINT workflow_jobs_command_shape CHECK(
  (kind IN ('stage_start','wait_recovery') AND job_key='stage_start') OR
  (kind='marketing_regeneration' AND job_key IN ('stage_start','regenerate:'||id::text)) OR
  (kind='storyboard_production' AND job_key ~ '^storyboard:[0-9a-f-]{36}$') OR
  (job_key ~ '^dag:[0-9a-f-]{36}:[1-9][0-9]*:[A-Za-z0-9][A-Za-z0-9_-]{0,63}$'
   AND kind ~ '^[a-z][a-z0-9_]{0,63}$' AND kind NOT IN ('stage_start','storyboard_production','wait_recovery','marketing_regeneration')));

CREATE OR REPLACE FUNCTION workflow_regeneration_job_integrity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN billing_marketing_budgets b ON b.workspace_id=a.workspace_id AND b.id=a.budget_id AND b.video_task_id=a.video_task_id
  JOIN workflow_runs r ON r.workspace_id=b.workspace_id AND r.project_id=b.project_id AND r.video_task_id=b.video_task_id AND r.billing_unit_id=COALESCE(a.funding_unit_id,b.base_unit_id)
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id AND s.run_id=r.id
  JOIN workflow_outbox o ON o.workspace_id=s.workspace_id AND o.run_id=s.run_id AND o.job_id=s.root_job_id
  WHERE a.workspace_id=NEW.workspace_id AND a.root_job_id=NEW.id AND r.id=NEW.run_id AND s.phase='preview' AND s.command_kind='marketing_regeneration'
   AND s.command_id=r.confirmation_id
   AND (a.funding_unit_id IS NULL AND o.kind='regeneration_ready'
    OR a.funding_unit_id IS NOT NULL AND r.stage='marketing_regeneration' AND o.kind='run_ready')
 ) THEN RAISE EXCEPTION 'WORKFLOW_REGENERATION_SCOPE_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;

DROP TRIGGER workflow_regeneration_job_complete ON workflow_jobs;
CREATE CONSTRAINT TRIGGER workflow_regeneration_job_complete AFTER INSERT ON workflow_jobs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.kind='marketing_regeneration')
 EXECUTE FUNCTION workflow_regeneration_job_integrity();

CREATE FUNCTION billing_marketing_regeneration_quote_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.billing_unit_id=a.funding_unit_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id AND s.run_id=r.id
  JOIN creation_confirmations c ON c.workspace_id=r.workspace_id AND c.id=r.confirmation_id AND c.created_by=a.actor_id
  JOIN billing_marketing_budgets b ON b.workspace_id=a.workspace_id AND b.id=a.budget_id AND b.video_task_id=a.video_task_id
  WHERE a.workspace_id=NEW.workspace_id AND a.funding_unit_id=NEW.id
   AND r.stage='marketing_regeneration' AND r.confirmation_id=NEW.confirmation_id
   AND NEW.scope->>'TaskID'=a.video_task_id::text AND NEW.scope->>'BudgetID'=a.budget_id::text
   AND NEW.scope->>'SourceRootID'=a.source_root_job_id::text AND NEW.scope->>'SourceOutputID'=a.source_output_id::text
   AND NEW.scope->>'ActionKind'=a.kind AND NEW.scope->>'Target'=a.target_key AND NEW.scope->>'ActorID'=a.actor_id::text
   AND NEW.scope->>'RequestID'=r.request_id::text
   AND NEW.scope->>'expiryEventId' IS NOT DISTINCT FROM a.expiry_event_id::text
   AND NEW.quote_snapshot->'parameterSnapshot'=b.document->'parameterSnapshot'
   AND jsonb_array_length(NEW.quote_snapshot->'lines')=1
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(b.document->'lines') original
    CROSS JOIN LATERAL (SELECT NEW.quote_snapshot#>'{lines,0}' line) q
    WHERE original->>'capabilityCode'=CASE a.kind WHEN 'keyframe' THEN 'image.generate' ELSE 'script.generate' END
     AND q.line->>'key'='preview_regeneration_'||a.kind
     AND q.line->>'quantity'='1' AND q.line->>'maxQuantity'='1'
     AND q.line - ARRAY['key','quantity','maxQuantity','coveredCredits','taskWaitCarry','estimateCredits','maxCredits']
       = original - ARRAY['key','quantity','maxQuantity','coveredCredits','taskWaitCarry','estimateCredits','maxCredits'])
 ) THEN RAISE EXCEPTION 'BILLING_MARKETING_REGENERATION_EXECUTION_REQUIRED'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_marketing_regeneration_quote_confirm AFTER INSERT OR UPDATE ON billing_units
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 WHEN (NEW.quote_status='confirmed' AND NEW.scope->>'kind'='marketing_preview_increment')
 EXECUTE FUNCTION billing_marketing_regeneration_quote_guard();

-- A paid preview can have both an original production reservation and its
-- own increment. Expiry closes each independently, subject to native risk.
CREATE OR REPLACE VIEW billing_task_wait_release_sources AS
 SELECT e.workspace_id,e.video_task_id,t.project_id,e.id AS expiry_event_id,o.occurred_at,b.id AS budget_id,b.base_unit_id,
  funding.unit_id AS funded_unit_id,funding.lines AS funded_lines
 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
 JOIN workflow_runs r ON r.workspace_id=s.workspace_id AND r.id=s.run_id
 JOIN billing_marketing_budgets b ON b.workspace_id=e.workspace_id AND b.video_task_id=e.video_task_id AND b.project_id=t.project_id
 JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id AND u.quote_status='confirmed'
 LEFT JOIN billing_marketing_preview_regenerations a ON a.workspace_id=s.workspace_id AND a.root_job_id=s.root_job_id
  AND a.video_task_id=s.video_task_id AND a.budget_id=b.id AND a.funding_unit_id=r.billing_unit_id AND r.stage='marketing_regeneration'
 CROSS JOIN LATERAL (
  SELECT b.base_unit_id,b.document->'lines'
   WHERE r.billing_unit_id=b.base_unit_id OR a.funding_unit_id IS NOT NULL
  UNION ALL
  SELECT r.billing_unit_id,u.quote_snapshot->'lines'
   WHERE a.funding_unit_id IS NOT NULL OR (r.stage='wait_recovery' AND EXISTS(
    SELECT 1 FROM workflow_task_wait_recovery_inputs c WHERE c.workspace_id=r.workspace_id AND c.run_id=r.id
     AND c.root_job_id=s.root_job_id AND c.billing_unit_id=r.billing_unit_id AND c.video_task_id=s.video_task_id))
 ) funding(unit_id,lines)
 WHERE e.wait_id IS NOT NULL AND e.status='user_not_continued'
 AND (
  (t.outcome_revision=e.revision AND t.status=e.status AND t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle)
  OR EXISTS(SELECT 1 FROM creation_task_outcome_events resumed JOIN creation_task_outcome_outbox receipt ON receipt.event_id=resumed.id
   WHERE resumed.workspace_id=e.workspace_id AND resumed.video_task_id=e.video_task_id AND resumed.resume_expiry_event_id=e.id
    AND resumed.scope_id IS NOT NULL AND resumed.status='queued')
 );

CREATE OR REPLACE FUNCTION billing_task_wait_release_progress_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' AND (OLD.expiry_event_id<>NEW.expiry_event_id OR OLD.completed_at IS NOT NULL) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_IMMUTABLE';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM billing_task_wait_release_sources WHERE expiry_event_id=NEW.expiry_event_id) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_SOURCE_INVALID';
 END IF;
 IF NEW.completed_at IS NOT NULL AND EXISTS(
  SELECT 1 FROM billing_task_wait_release_sources source CROSS JOIN LATERAL jsonb_array_elements(source.funded_lines) l
   WHERE source.expiry_event_id=NEW.expiry_event_id AND NOT EXISTS(
    SELECT 1 FROM billing_settlement_actions a WHERE a.workspace_id=source.workspace_id AND a.unit_id=source.funded_unit_id
     AND a.line_key=l->>'key' AND a.kind='close')) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_LINES_OPEN';
 END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION ai_control_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM ai_execution_control_outbox o
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
  JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.id=a.run_id
  JOIN billing_marketing_budgets b ON b.workspace_id=r.workspace_id AND b.video_task_id=r.video_task_id
  JOIN billing_settlement_actions s ON s.workspace_id=a.workspace_id AND s.unit_id=a.billing_unit_id AND s.id=NEW.effect_id
  JOIN billing_units u ON u.workspace_id=s.workspace_id AND u.id=s.unit_id
  WHERE o.event_id=NEW.event_id AND o.workspace_id=NEW.workspace_id AND o.attempt_id=NEW.attempt_id
  AND a.attempt_number=1 AND a.billing_unit_id=NEW.unit_id AND r.workflow_type='marketing_video' AND r.funding_kind='quote'
  AND ((r.stage<>'wait_recovery' AND b.base_unit_id=a.billing_unit_id)
   OR (r.stage='marketing_regeneration' AND EXISTS(SELECT 1 FROM billing_marketing_preview_regenerations increment
    LEFT JOIN workflow_dags g ON g.workspace_id=increment.workspace_id AND g.root_job_id=increment.root_job_id AND g.run_id=r.id
    LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.job_id=a.job_id
    WHERE increment.workspace_id=r.workspace_id AND increment.video_task_id=r.video_task_id AND increment.budget_id=b.id
     AND increment.funding_unit_id=r.billing_unit_id AND increment.funding_unit_id=a.billing_unit_id
     AND ((increment.kind='script_and_storyboard' AND increment.root_job_id=a.job_id AND a.capability_code='script.generate')
      OR (increment.kind='keyframe' AND n.kind='regeneration_keyframe' AND a.capability_code='image.generate'))))
   OR (r.stage='wait_recovery' AND EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
    JOIN workflow_dags g ON g.workspace_id=c.workspace_id AND g.run_id=c.run_id AND g.root_job_id=c.root_job_id
    JOIN workflow_dag_cycle_nodes n ON n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.job_id=a.job_id AND n.reused_result_id IS NULL
    JOIN ai_execution_control_status ticket ON ticket.workspace_id=a.workspace_id AND ticket.attempt_id=a.id
    WHERE c.workspace_id=r.workspace_id AND c.run_id=r.id AND c.billing_unit_id=a.billing_unit_id
     AND s.line_key=c.quote_scope#>>'{demand,lineKey}'
     AND ((n.kind='wait_recovery_keyframe' AND a.capability_code='image.generate') OR (n.kind='wait_recovery_video' AND a.capability_code='video.image_to_video'))
     AND EXISTS(SELECT 1 FROM jsonb_array_elements(c.quote_scope#>'{demand,nodes}') item
      WHERE item->>'nodeKey'=n.node_key AND item->>'itemKey'=ticket.item_key))))
  AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')
  AND s.line_key=NEW.line_key AND s.kind='close' AND s.charged=0 AND s.document->'Fact'->>'ProofID'=o.event_id::text
  AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') x WHERE x->>'key'=s.line_key AND x->>'capabilityCode'=a.capability_code)
 ) THEN RAISE EXCEPTION 'AI_CONTROL_CONSUMPTION_SOURCE_INVALID'; END IF;
 RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION creation_scoped_wait_return_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM workflow_task_wait_recovery_commands c
  JOIN creation_task_execution_scopes s ON s.workspace_id=c.workspace_id AND s.run_id=c.run_id AND s.root_job_id=c.root_job_id
  JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.id=c.expiry_event_id
  JOIN creation_video_tasks t ON t.workspace_id=s.workspace_id AND t.id=s.video_task_id
  WHERE c.workspace_id=NEW.workspace_id AND c.expiry_event_id=NEW.resume_expiry_event_id AND c.root_job_id=NEW.scope_id
   AND s.video_task_id=NEW.video_task_id AND s.command_kind='wait_recovery' AND s.command_id=e.id
   AND e.video_task_id=NEW.video_task_id AND e.scope_id IS NOT NULL AND e.wait_id IS NOT NULL
   AND e.status=NEW.previous_status AND e.revision+1=NEW.revision
   AND t.execution_scope_id=NEW.scope_id AND t.execution_cycle=NEW.cycle AND t.outcome_revision=NEW.revision AND t.status=NEW.status
  UNION ALL
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id
  JOIN creation_task_outcome_events e ON e.workspace_id=a.workspace_id AND e.id=a.expiry_event_id
  JOIN creation_video_tasks t ON t.workspace_id=s.workspace_id AND t.id=s.video_task_id
  WHERE a.workspace_id=NEW.workspace_id AND a.video_task_id=NEW.video_task_id AND a.funding_unit_id IS NOT NULL
   AND a.root_job_id=NEW.scope_id AND a.expiry_event_id=NEW.resume_expiry_event_id
   AND s.video_task_id=NEW.video_task_id AND s.command_kind='marketing_regeneration'
   AND e.video_task_id=NEW.video_task_id AND e.scope_id IS NOT NULL AND e.wait_id IS NOT NULL
   AND e.status=NEW.previous_status AND e.revision+1=NEW.revision
   AND t.execution_scope_id=NEW.scope_id AND t.execution_cycle=NEW.cycle AND t.outcome_revision=NEW.revision AND t.status=NEW.status
 ) THEN RAISE EXCEPTION 'CREATION_SCOPED_WAIT_RETURN_SOURCE_INVALID'; END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION creation_scoped_wait_return_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status<>'queued' OR NEW.execution_cycle<>0 OR NOT EXISTS(
  SELECT 1 FROM workflow_task_wait_recovery_commands c JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.id=c.expiry_event_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=c.workspace_id AND s.root_job_id=c.root_job_id AND s.run_id=c.run_id
  WHERE c.workspace_id=OLD.workspace_id AND e.video_task_id=OLD.id AND e.scope_id=OLD.execution_scope_id
   AND e.revision=OLD.outcome_revision AND e.cycle=OLD.execution_cycle AND e.status=OLD.status AND e.wait_id IS NOT NULL
   AND s.video_task_id=NEW.id AND s.root_job_id=NEW.execution_scope_id AND s.command_kind='wait_recovery' AND s.command_id=e.id
  UNION ALL
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN creation_task_outcome_events e ON e.workspace_id=a.workspace_id AND e.id=a.expiry_event_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id
  WHERE a.workspace_id=OLD.workspace_id AND a.video_task_id=OLD.id AND a.funding_unit_id IS NOT NULL
   AND e.video_task_id=OLD.id AND e.scope_id=OLD.execution_scope_id AND e.revision=OLD.outcome_revision
   AND e.cycle=OLD.execution_cycle AND e.status=OLD.status AND e.wait_id IS NOT NULL
   AND s.video_task_id=NEW.id AND s.root_job_id=NEW.execution_scope_id AND s.command_kind='marketing_regeneration'
 ) THEN RAISE EXCEPTION 'CREATION_SCOPED_WAIT_RETURN_UNAUTHORIZED'; END IF;
 RETURN NEW;
END $$;
