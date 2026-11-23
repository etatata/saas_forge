-- Match the separately funded composition node without changing historical rows.
ALTER TABLE work_versions DROP CONSTRAINT work_versions_node_kind_check,
 ADD CONSTRAINT work_versions_node_kind_check CHECK(node_kind IN ('compose','wait_recovery_compose'));

CREATE OR REPLACE FUNCTION media_production_range_source() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 scope jsonb; expected jsonb; sample boolean; recovered_unit uuid;
BEGIN
 IF NEW.node_kind='wait_recovery_compose' THEN
  SELECT p.production_scope,c.billing_unit_id INTO scope,recovered_unit
  FROM workflow_dags g JOIN workflow_task_wait_recovery_inputs c ON c.workspace_id=g.workspace_id AND c.run_id=g.run_id AND c.root_job_id=g.root_job_id
  JOIN workflow_storyboard_releases p ON p.workspace_id=c.workspace_id AND p.id::text=c.quote_scope#>>'{source,commandId}'
   AND p.job_id::text=c.quote_scope#>>'{source,rootJobId}' AND p.document_digest=c.quote_scope#>>'{source,commandDigest}'
  WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id;
  IF NOT FOUND THEN RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT'; END IF;
 ELSE
 SELECT p.production_scope INTO scope
 FROM workflow_dags g JOIN workflow_storyboard_releases p ON p.workspace_id=g.workspace_id AND p.job_id=g.root_job_id
 WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id;
 END IF;
 IF scope IS NOT NULL THEN
  sample := (scope->>'firstEndMs')::bigint < (scope->>'durationMs')::bigint;
  expected := jsonb_build_object('purpose',CASE WHEN sample THEN 'sample' ELSE 'final' END,
   'unitId',COALESCE(to_jsonb(recovered_unit),scope->'unitId'),'endMs',scope->'firstEndMs','durationMs',scope->'durationMs');
  IF NEW.node_key <> (CASE WHEN sample THEN 'compose_sample' ELSE 'compose' END) THEN
   RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
  END IF;
 ELSIF NEW.node_key='compose_sample' THEN
  RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
 END IF;
 IF NEW.production_range IS DISTINCT FROM expected THEN
  RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
 END IF;
 RETURN NEW;
END$$;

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
