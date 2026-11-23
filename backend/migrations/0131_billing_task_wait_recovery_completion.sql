-- A separately funded recovery completion consumes only its confirmed node.
CREATE FUNCTION billing_task_wait_recovery_completion_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE line jsonb; metered numeric; gross numeric; closed boolean; total numeric; charge numeric;
BEGIN
 IF NOT (
  EXISTS(SELECT 1 FROM billing_units u WHERE u.workspace_id=NEW.workspace_id AND u.id=NEW.unit_id
   AND u.scope->>'kind'='marketing_wait_recovery')
  OR EXISTS(SELECT 1 FROM creation_stage_outputs o JOIN workflow_runs r ON r.workspace_id=o.workspace_id AND r.id=o.run_id
   LEFT JOIN creation_stage_publications p ON p.workspace_id=o.workspace_id AND p.output_id=o.id
   WHERE o.workspace_id=NEW.workspace_id AND r.stage='wait_recovery'
    AND (o.id::text=NEW.document->'Fact'->>'OutputID' OR p.result_id::text=NEW.document->'Fact'->>'ProofID' OR p.result_id=NEW.id))
 ) THEN RETURN NEW; END IF;

 PERFORM 1 FROM billing_wallets w WHERE w.workspace_id=NEW.workspace_id FOR UPDATE;
 PERFORM pg_advisory_xact_lock(hashtextextended('ai-account:'||a.provider||':'||a.account_ref||':'||a.region,0))
  FROM creation_stage_publications p JOIN creation_stage_outputs o ON o.workspace_id=p.workspace_id AND o.id=p.output_id
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id WHERE p.workspace_id=NEW.workspace_id AND p.result_id=NEW.id;

 IF NOT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs command
  JOIN workflow_dags g ON g.workspace_id=command.workspace_id AND g.run_id=command.run_id AND g.root_job_id=command.root_job_id
  JOIN workflow_dag_checkpoints cp ON cp.workspace_id=g.workspace_id AND cp.run_id=g.run_id AND cp.graph_id=g.id AND cp.result_id=NEW.id
  JOIN workflow_dag_nodes node ON node.workspace_id=g.workspace_id AND node.graph_id=g.id AND node.node_key=cp.node_key
  JOIN creation_stage_publications p ON p.workspace_id=cp.workspace_id AND p.job_id=cp.job_id AND p.result_id=cp.result_id
  JOIN creation_stage_outputs o ON o.workspace_id=p.workspace_id AND o.id=p.output_id AND o.run_id=cp.run_id AND o.job_id=cp.job_id
  JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id AND a.run_id=o.run_id AND a.job_id=o.job_id
  JOIN ai_native_usage n ON n.workspace_id=a.workspace_id AND n.attempt_id=a.id AND n.capability_code=a.capability_code
  JOIN billing_marketing_budgets b ON b.workspace_id=o.workspace_id AND b.video_task_id=o.task_id AND b.project_id=o.project_id
  JOIN file_versions v ON v.workspace_id=o.workspace_id AND v.id=o.file_version_id AND v.file_id=o.file_id AND v.state='ready'
  JOIN billing_units u ON u.workspace_id=command.workspace_id AND u.id=command.billing_unit_id
  WHERE command.workspace_id=NEW.workspace_id AND command.billing_unit_id=NEW.unit_id AND b.base_unit_id<>NEW.unit_id
   AND o.task_id=command.video_task_id AND o.project_id=command.project_id
   AND NEW.document->'Fact'->>'Reason'='initial'
   AND NEW.document->'Fact'->>'PolicyVersion'='credits-policy-m1-internal-r3-cumulative-v1'
   AND NEW.document->>'MeteredQuantity'=NEW.document->'Fact'->>'Quantity'
   AND NEW.document->'Fact'->>'ProofID'=cp.result_id::text AND NEW.document->'Fact'->>'RepairScopeID'=b.id::text
   AND NEW.document->'Fact'->>'OutputID'=o.id::text AND NEW.document->'Fact'->>'LogicalUnitID'=o.id::text
   AND NEW.document->'Fact'->>'OutputDigest'=o.digest AND cp.output_digest=o.digest
   AND a.billing_unit_id=NEW.unit_id AND a.attempt_number=1
   AND a.capability_version_id::text=u.quote_snapshot#>>'{lines,0,capabilityVersionId}'
   AND a.tier_version_id::text=u.quote_snapshot#>>'{lines,0,tierVersionId}'
   AND a.capability_code=u.quote_snapshot#>>'{lines,0,capabilityCode}'
   AND NEW.line_key=command.quote_scope#>>'{demand,lineKey}'
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(command.quote_scope#>'{demand,nodes}') item
    WHERE item->>'nodeKey'=cp.node_key AND item->>'itemKey'=o.item_key)
   AND (SELECT state FROM ai_submission_observations s WHERE s.workspace_id=a.workspace_id AND s.attempt_id=a.id ORDER BY s.sequence DESC LIMIT 1)='succeeded'
   AND NOT EXISTS(SELECT 1 FROM creation_stage_consumptions c WHERE c.workspace_id=o.workspace_id AND c.output_id=o.id AND c.outcome='control_closed')
   AND NOT EXISTS(SELECT 1 FROM ai_attempts peer JOIN ai_execution_control_outbox event ON event.workspace_id=peer.workspace_id AND event.attempt_id=peer.id
    JOIN workflow_runs source ON source.workspace_id=peer.workspace_id AND source.id=peer.run_id AND source.funding_kind='quote'
    WHERE peer.workspace_id=a.workspace_id AND peer.billing_unit_id=a.billing_unit_id AND peer.capability_code=a.capability_code
     AND peer.attempt_number=1 AND event.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed'))
   AND v.sha256=o.digest AND v.byte_size=o.byte_size
   AND ((node.kind='wait_recovery_keyframe' AND o.kind='keyframe' AND n.capability_code='image.generate'
     AND u.quote_snapshot#>>'{lines,0,unit}' IN ('request','call','unit','image') AND NEW.document->'Fact'->>'Quantity'=n.image_count::text)
    OR (node.kind='wait_recovery_video' AND o.kind='video' AND n.capability_code='video.image_to_video'
     AND NEW.document->'Fact'->>'Quantity'=CASE
      WHEN u.quote_snapshot#>>'{lines,0,unit}'='second' THEN n.video_seconds::text
      WHEN u.quote_snapshot#>>'{lines,0,unit}' IN ('request','call','unit','shot') THEN n.video_count::text END))
 ) THEN RAISE EXCEPTION 'BILLING_TASK_WAIT_RECOVERY_COMPLETION_INVALID'; END IF;

 -- Match the billing domain's cumulative rounding for new logical units.
 -- The carried quantity and credit offset belong to the confirmed quote.
 SELECT u.quote_snapshot->'lines'->0 INTO STRICT line FROM billing_units u
  WHERE u.workspace_id=NEW.workspace_id AND u.id=NEW.unit_id;
 SELECT COALESCE(sum((a.document->>'MeteredQuantity')::numeric),0),COALESCE(sum(a.charged::numeric+a.waived_credits),0),COALESCE(bool_or(a.kind='close'),false)
  INTO metered,gross,closed FROM billing_settlement_actions a
  WHERE a.workspace_id=NEW.workspace_id AND a.unit_id=NEW.unit_id AND a.line_key=NEW.line_key;
 total:=COALESCE((line#>>'{taskWaitCarry,quantity}')::numeric,0)+metered+(NEW.document->>'MeteredQuantity')::numeric;
 charge:=GREATEST(0,ceil(total*(line->>'creditsPerUnit')::numeric)-COALESCE((line->>'coveredCredits')::numeric,0));
 IF closed OR total>(line->>'maxQuantity')::numeric OR charge>(line->>'maxCredits')::numeric OR NEW.charged<>charge-gross THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RECOVERY_CHARGE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_task_wait_recovery_completion BEFORE INSERT ON billing_settlement_actions FOR EACH ROW
 WHEN (NEW.kind='complete') EXECUTE FUNCTION billing_task_wait_recovery_completion_guard();

CREATE FUNCTION creation_task_wait_recovery_settlement_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM creation_stage_outputs o JOIN workflow_runs r ON r.workspace_id=o.workspace_id AND r.id=o.run_id
  WHERE o.workspace_id=NEW.workspace_id AND o.id=NEW.output_id AND r.stage='wait_recovery'
   AND NOT EXISTS(SELECT 1 FROM billing_settlement_actions a WHERE a.workspace_id=r.workspace_id AND a.unit_id=r.billing_unit_id
    AND a.id=NEW.result_id AND a.kind='complete' AND a.document->'Fact'->>'OutputID'=NEW.output_id::text)) THEN
  RAISE EXCEPTION 'CREATION_TASK_WAIT_RECOVERY_SETTLEMENT_REQUIRED';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_task_wait_recovery_settlement BEFORE INSERT ON creation_stage_consumptions FOR EACH ROW
 WHEN (NEW.outcome='settled') EXECUTE FUNCTION creation_task_wait_recovery_settlement_guard();

CREATE FUNCTION billing_task_wait_recovery_ledger_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM billing_reservations r JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id
  WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.reservation_id AND u.scope->>'kind'='marketing_wait_recovery')
 AND NOT EXISTS(SELECT 1 FROM billing_settlement_actions a WHERE a.workspace_id=NEW.workspace_id
  AND a.reservation_id=NEW.reservation_id AND a.unit_id=NEW.billing_unit_id
  AND ((NEW.kind='generation_settle' AND a.kind='complete' AND a.charge_ledger_id=NEW.id AND a.charged=NEW.amount)
   OR (NEW.kind='generation_release' AND a.kind='close' AND a.release_ledger_id=NEW.id AND a.released=NEW.amount))) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RECOVERY_ACTION_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_task_wait_recovery_ledger AFTER INSERT ON billing_ledger
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.kind IN ('generation_settle','generation_release'))
 EXECUTE FUNCTION billing_task_wait_recovery_ledger_guard();
