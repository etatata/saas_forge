-- Lease only the approved suffix and project final output back onto the original task scope.
CREATE OR REPLACE FUNCTION workflow_dag_job_eligible(wid uuid,jid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN j.job_key LIKE 'dag:%' THEN EXISTS(
 SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
 WHERE n.workspace_id=wid AND n.job_id=jid AND n.reused_result_id IS NULL AND g.current_cycle=n.cycle AND n.state IN ('ready','running')
 AND (g.sample_continuation_id IS NULL OR EXISTS(
  SELECT 1 FROM workflow_sample_continuations c
  JOIN workflow_storyboard_releases r ON r.workspace_id=c.workspace_id AND r.id=c.release_id AND r.run_id=g.run_id
  JOIN workflow_dags sample ON sample.workspace_id=r.workspace_id AND sample.root_job_id=r.job_id AND sample.id=c.sample_graph_id
  JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.id=r.video_task_id
  WHERE c.workspace_id=g.workspace_id AND c.id=g.sample_continuation_id AND c.graph_id=g.id
   AND t.execution_scope_id=r.job_id AND t.status IN ('queued','running')
   AND sample.current_cycle::text=c.document#>>'{Source,SampleCycle}'))
 AND NOT EXISTS(SELECT 1 FROM workflow_dag_edges e JOIN workflow_dag_cycle_nodes p ON p.workspace_id=e.workspace_id AND p.graph_id=e.graph_id AND p.cycle=n.cycle AND p.node_key=e.upstream_key WHERE e.workspace_id=n.workspace_id AND e.graph_id=n.graph_id AND e.node_key=n.node_key AND p.state<>'succeeded')) ELSE true END
 FROM workflow_jobs j WHERE j.workspace_id=wid AND j.id=jid
$$;

CREATE OR REPLACE FUNCTION media_production_range_source() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 scope jsonb; expected jsonb; sample boolean; recovered_unit uuid;
BEGIN
 SELECT jsonb_build_object('purpose','final','unitId',r.production_scope->'unitId',
  'endMs',r.production_scope->'durationMs','durationMs',r.production_scope->'durationMs') INTO expected
 FROM workflow_dags g JOIN workflow_sample_continuations c ON c.workspace_id=g.workspace_id AND c.id=g.sample_continuation_id AND c.graph_id=g.id
 JOIN workflow_storyboard_releases r ON r.workspace_id=c.workspace_id AND r.id=c.release_id AND r.run_id=g.run_id
 WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id;
 IF FOUND THEN
  IF NEW.node_key<>'compose' OR NEW.node_kind<>'compose' OR NEW.production_range IS DISTINCT FROM expected THEN
   RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
  END IF;
  RETURN NEW;
 END IF;
 IF NEW.node_kind='wait_recovery_compose' THEN
  SELECT CASE WHEN origin.quote_scope ? 'storyboard' THEN origin.quote_scope#>'{storyboard,production}' ELSE p.production_scope END,c.billing_unit_id INTO scope,recovered_unit
  FROM workflow_dags g JOIN workflow_task_wait_recovery_inputs c ON c.workspace_id=g.workspace_id AND c.run_id=g.run_id AND c.root_job_id=g.root_job_id
  CROSS JOIN LATERAL workflow_task_wait_recovery_origin(c.workspace_id,c.run_id,c.root_job_id) origin
  LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=c.workspace_id AND p.id::text=origin.quote_scope#>>'{source,commandId}'
   AND p.job_id::text=origin.quote_scope#>>'{source,rootJobId}' AND p.document_digest=origin.quote_scope#>>'{source,commandDigest}'
  WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id AND (p.id IS NOT NULL OR origin.quote_scope ? 'storyboard');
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

CREATE OR REPLACE FUNCTION creation_final_output_source() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_execution_scopes s
  JOIN workflow_dags g ON g.workspace_id=s.workspace_id AND g.run_id=s.run_id
  LEFT JOIN workflow_sample_continuations continuation ON continuation.workspace_id=g.workspace_id
   AND continuation.id=g.sample_continuation_id AND continuation.graph_id=g.id
  LEFT JOIN workflow_dags sample ON sample.workspace_id=g.workspace_id AND sample.id=continuation.sample_graph_id
  JOIN work_versions v ON v.workspace_id=g.workspace_id AND v.graph_id=g.id AND v.run_id=s.run_id AND v.video_task_id=s.video_task_id
  JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
  JOIN workflow_dag_cycles c ON c.workspace_id=g.workspace_id AND c.graph_id=g.id AND c.cycle=g.current_cycle
  WHERE s.workspace_id=NEW.workspace_id AND s.root_job_id=NEW.scope_id AND s.phase='production'
   AND v.id=NEW.work_version_id AND o.result_id=NEW.result_id AND o.cycle=g.current_cycle
   AND ((g.sample_continuation_id IS NULL AND g.root_job_id=s.root_job_id AND NEW.cycle=g.current_cycle)
    OR (sample.root_job_id=s.root_job_id AND sample.run_id=s.run_id AND v.node_key='compose'
     AND NEW.cycle=g.current_cycle+(continuation.document#>>'{Source,SampleCycle}')::bigint))) THEN
  RAISE EXCEPTION 'TASK_FINAL_OUTPUT_SOURCE_CONFLICT';
 END IF;
 RETURN NEW;
END$$;

CREATE OR REPLACE FUNCTION creation_task_control_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_root uuid;source_cycle bigint;t creation_video_tasks;e creation_task_outcome_events;
BEGIN
 SELECT COALESCE(sample.root_job_id,g.root_job_id,j.id),COALESCE(n.cycle,0)+COALESCE((continuation.document#>>'{Source,SampleCycle}')::bigint,0) INTO source_root,source_cycle
 FROM ai_execution_control_outbox o JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id
 JOIN workflow_jobs j ON j.workspace_id=a.workspace_id AND j.id=a.job_id AND j.run_id=a.run_id
 JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id
 LEFT JOIN workflow_dag_cycle_nodes n ON n.workspace_id=j.workspace_id AND n.job_id=j.id AND n.reused_result_id IS NULL
 LEFT JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
 LEFT JOIN workflow_sample_continuations continuation ON continuation.workspace_id=g.workspace_id
  AND continuation.id=g.sample_continuation_id AND continuation.graph_id=g.id
 LEFT JOIN workflow_dags sample ON sample.workspace_id=g.workspace_id AND sample.id=continuation.sample_graph_id
 WHERE o.event_id=NEW.source_event_id AND o.workspace_id=NEW.workspace_id AND o.kind=NEW.kind AND o.occurred_at=NEW.occurred_at
 AND a.attempt_number=1 AND r.video_task_id=NEW.video_task_id AND r.workflow_type='marketing_video';
 IF NOT FOUND OR source_root<>NEW.scope_id OR source_cycle<>NEW.source_cycle THEN RAISE EXCEPTION 'TASK_CONTROL_SOURCE_INVALID';END IF;
 SELECT * INTO STRICT t FROM creation_video_tasks WHERE workspace_id=NEW.workspace_id AND id=NEW.video_task_id;
 IF NEW.outcome='stale' AND t.execution_scope_id IS NOT DISTINCT FROM NEW.scope_id THEN RAISE EXCEPTION 'TASK_CONTROL_STALE_INVALID';END IF;
 IF NEW.outcome='applied' THEN
  SELECT * INTO STRICT e FROM creation_task_outcome_events WHERE id=NEW.outcome_event_id;
  IF e.workspace_id<>NEW.workspace_id OR e.video_task_id<>NEW.video_task_id OR e.scope_id<>NEW.scope_id OR e.cycle<>NEW.cycle
   OR e.control_source_id<>NEW.source_event_id OR e.control_kind<>NEW.kind OR t.execution_scope_id IS DISTINCT FROM NEW.scope_id
   OR NEW.cycle<>COALESCE((SELECT COALESCE(suffix.current_cycle+(continuation.document#>>'{Source,SampleCycle}')::bigint,g.current_cycle)
    FROM workflow_dags g LEFT JOIN workflow_sample_continuations continuation ON continuation.workspace_id=g.workspace_id AND continuation.sample_graph_id=g.id
    LEFT JOIN workflow_dags suffix ON suffix.workspace_id=g.workspace_id AND suffix.id=continuation.graph_id
    WHERE g.workspace_id=NEW.workspace_id AND g.root_job_id=NEW.scope_id),0)
   OR (NEW.kind='canceled' AND e.status<>'canceled')
   OR (NEW.kind IN ('queue_expired','attempt_limit','risk_closed','scope_closed') AND e.status<>'failed')
   OR (NEW.kind IN ('business_timeout','cancel_requested') AND (e.status NOT IN ('queued','running','awaiting_input') OR (NEW.source_cycle<>NEW.cycle AND NOT(NEW.source_cycle=0 AND NEW.cycle=1))))
  THEN RAISE EXCEPTION 'TASK_CONTROL_OUTCOME_INVALID';END IF;
 END IF;
 RETURN NULL;
END $$;
