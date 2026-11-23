-- Follow immutable prior commands within the same recovery phase.
CREATE FUNCTION workflow_task_wait_recovery_origin(wid uuid, run uuid, root uuid)
RETURNS TABLE(expiry_event_id uuid, quote_scope jsonb) LANGUAGE sql STABLE AS $$
 WITH RECURSIVE chain AS (
  SELECT c.* FROM workflow_task_wait_recovery_inputs c
   WHERE c.workspace_id=wid AND c.run_id=run AND c.root_job_id=root
  UNION
  SELECT p.* FROM chain n JOIN workflow_task_wait_recovery_inputs p ON p.workspace_id=n.workspace_id
   AND p.project_id=n.project_id AND p.video_task_id=n.video_task_id
   AND p.run_id::text=n.quote_scope#>>'{source,runId}' AND p.root_job_id::text=n.quote_scope#>>'{source,rootJobId}'
   AND p.expiry_event_id::text=n.quote_scope#>>'{source,commandId}'
  WHERE n.quote_scope ? 'continuation'
 )
 SELECT c.expiry_event_id,c.quote_scope FROM chain c WHERE NOT (c.quote_scope ? 'continuation');
$$;

CREATE OR REPLACE FUNCTION workflow_task_wait_recovery_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM workflow_runs r
  JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.id=NEW.root_job_id
  JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id AND u.confirmation_id=r.confirmation_id
  JOIN billing_reservations b ON b.workspace_id=u.workspace_id AND b.billing_unit_id=u.id AND b.kind='generation'
  JOIN creation_confirmations i ON i.workspace_id=r.workspace_id AND i.id=r.confirmation_id
  JOIN creation_task_outcome_events e ON e.workspace_id=r.workspace_id AND e.video_task_id=r.video_task_id AND e.id=NEW.expiry_event_id
  JOIN creation_task_execution_scopes old_scope ON old_scope.workspace_id=e.workspace_id AND old_scope.root_job_id=e.scope_id
  JOIN creation_task_execution_scopes new_scope ON new_scope.workspace_id=r.workspace_id AND new_scope.run_id=r.id AND new_scope.root_job_id=j.id
  JOIN creation_task_outcome_events next ON next.workspace_id=r.workspace_id AND next.video_task_id=r.video_task_id
   AND next.scope_id=j.id AND next.resume_expiry_event_id=e.id
  JOIN creation_task_outcome_outbox outgoing ON outgoing.event_id=next.id
  LEFT JOIN workflow_task_wait_recovery_inputs previous ON previous.workspace_id=e.workspace_id AND previous.root_job_id=old_scope.root_job_id
   AND previous.run_id=old_scope.run_id AND previous.video_task_id=e.video_task_id
  LEFT JOIN LATERAL workflow_task_wait_recovery_origin(e.workspace_id,previous.run_id,previous.root_job_id) origin
   ON old_scope.command_kind='wait_recovery' AND u.scope ? 'storyboard'
  JOIN billing_task_wait_releases p ON p.workspace_id=e.workspace_id AND p.action_id::text=u.scope#>>'{remainder,0,CloseActionID}'
  JOIN billing_marketing_budgets original ON original.workspace_id=e.workspace_id AND original.id=p.budget_id
   AND original.video_task_id=e.video_task_id AND original.project_id=r.project_id
  JOIN billing_settlement_actions a ON a.workspace_id=p.workspace_id AND a.id=p.action_id
  WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.run_id AND r.funding_kind='quote'
   AND r.workflow_type='marketing_video' AND r.stage='wait_recovery' AND j.kind='wait_recovery' AND j.job_key='stage_start'
   AND i.video_task_id=r.video_task_id AND i.stage=r.stage
   AND b.status='open' AND b.amount=(u.quote_snapshot->>'maxCredits')::bigint AND u.quote_status='confirmed'
   AND u.scope->>'kind'='marketing_wait_recovery' AND u.scope->>'expiryEventId'=e.id::text AND u.scope->>'videoTaskId'=r.video_task_id::text
   AND u.scope->>'originalScopeId'=e.scope_id::text AND u.scope->>'originalCycle'=e.cycle::text AND u.scope->>'taskOutcomeRevision'=e.revision::text
   AND (u.quote_snapshot->>'projectRevision')::bigint=r.project_revision AND u.quote_snapshot->>'projectRef'=r.project_id::text
   AND p.action_id::text=u.scope->'remainder'->0->>'CloseActionID' AND p.line_key=u.scope->'demand'->>'lineKey'
   AND a.released>=b.amount
   AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND old_scope.run_id<>r.id
   AND new_scope.command_id=e.id AND new_scope.command_kind=j.kind
   AND ((NOT (u.scope ? 'storyboard') AND new_scope.phase=old_scope.phase AND e.previous_status='failed' AND p.expiry_event_id=e.id
     AND ((old_scope.command_kind IN ('stage_start','storyboard_production') AND NOT (u.scope ? 'continuation') AND p.unit_id=original.base_unit_id)
      OR (old_scope.command_kind='wait_recovery' AND u.scope->>'continuation'=old_scope.phase AND p.unit_id=previous.billing_unit_id
       AND u.scope#>>'{demand,lineKey}'=previous.quote_scope#>>'{demand,lineKey}'
       AND u.scope#>>'{remainder,0,capabilityCode}'=previous.quote_scope#>>'{remainder,0,capabilityCode}'
       AND CASE old_scope.phase WHEN 'production' THEN u.scope#>>'{remainder,0,capabilityCode}'='video.image_to_video'
        WHEN 'preview' THEN u.scope#>>'{remainder,0,capabilityCode}'='image.generate' ELSE false END))
     AND EXISTS(SELECT 1 FROM creation_task_waits w WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id
      AND w.video_task_id=e.video_task_id AND w.kind='recovery' AND w.task_status=e.previous_status AND w.task_revision+1=e.revision))
    OR (u.scope ? 'storyboard' AND NOT (u.scope ? 'continuation') AND old_scope.phase='preview' AND new_scope.phase='production'
     AND e.previous_status='awaiting_confirmation' AND u.scope#>>'{source,commandKind}'=old_scope.command_kind AND p.unit_id=original.base_unit_id
     AND ((old_scope.command_kind='stage_start' AND p.expiry_event_id=e.id AND NOT (u.scope->'storyboard' ? 'compilerRunId'))
      OR (old_scope.command_kind='wait_recovery' AND p.expiry_event_id=origin.expiry_event_id
       AND NOT (origin.quote_scope ? 'storyboard') AND origin.quote_scope#>>'{source,commandKind}'='stage_start'
       AND origin.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
       AND origin.quote_scope#>>'{source,runId}'=u.scope#>>'{storyboard,compilerRunId}'
       AND EXISTS(SELECT 1 FROM workflow_runs source WHERE source.workspace_id=r.workspace_id
        AND source.id::text=u.scope#>>'{storyboard,compilerRunId}' AND source.billing_unit_id=original.base_unit_id
        AND source.video_task_id=r.video_task_id AND source.request_id=r.request_id AND source.project_id=r.project_id)
       AND EXISTS(SELECT 1 FROM billing_task_wait_release_progress closed WHERE closed.expiry_event_id=e.id AND closed.completed_at IS NOT NULL)))
     AND EXISTS(SELECT 1 FROM creation_task_waits w JOIN workflow_dags g ON g.workspace_id=w.workspace_id AND g.root_job_id=w.scope_id
      JOIN workflow_dag_cycles gc ON gc.workspace_id=g.workspace_id AND gc.graph_id=g.id AND gc.cycle=w.cycle
      WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id AND w.video_task_id=e.video_task_id
       AND w.kind='storyboard' AND w.task_status=e.previous_status AND w.task_revision+1=e.revision AND gc.status='succeeded')
     AND EXISTS(SELECT 1 FROM creation_storyboard_documents d JOIN creation_storyboard_versions v
       ON v.workspace_id=d.workspace_id AND v.project_id=d.project_id AND v.document_id=d.id AND v.revision=d.revision
      WHERE d.workspace_id=r.workspace_id AND d.project_id=r.project_id
       AND d.document=v.document AND v.document=u.scope#>'{storyboard,snapshot}'
       AND v.document->>'confirmed'='true' AND v.revision::text=u.scope#>>'{storyboard,revision}'
       AND v.document->>'digest'=u.scope#>>'{storyboard,digest}' AND v.document->>'projectRevision'=r.project_revision::text)
     AND (u.scope#>'{storyboard,production}' IS NULL OR (
       u.scope#>>'{storyboard,production,unitId}'=p.unit_id::text
       AND u.scope#>>'{storyboard,production,firstEndMs}'=u.scope#>>'{storyboard,production,durationMs}'))
     AND EXISTS (SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') x
      WHERE x->>'key'=p.line_key AND x->>'capabilityCode'='video.image_to_video')))
   AND next.previous_status=e.status AND next.status='queued' AND next.cycle=0 AND next.revision=e.revision+1
   AND EXISTS(SELECT 1 FROM creation_task_events q WHERE q.workspace_id=r.workspace_id AND q.run_id=r.id
    AND q.kind='stage_queued' AND q.actor_id=NEW.actor_id)
 ) THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;


CREATE OR REPLACE FUNCTION workflow_task_wait_recovery_source_matches(wid uuid,run uuid,root uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.video_task_id=c.video_task_id AND e.id=c.expiry_event_id
   JOIN workflow_dags old ON old.workspace_id=e.workspace_id AND old.root_job_id=e.scope_id AND old.current_cycle=e.cycle
   JOIN workflow_dag_cycles cycle ON cycle.workspace_id=old.workspace_id AND cycle.graph_id=old.id AND cycle.cycle=e.cycle
   JOIN workflow_runs r ON r.workspace_id=old.workspace_id AND r.id=old.run_id AND r.video_task_id=e.video_task_id AND r.project_id=c.project_id
   JOIN workflow_jobs j ON j.workspace_id=old.workspace_id AND j.run_id=old.run_id AND j.id=old.root_job_id
   LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=old.workspace_id AND p.run_id=old.run_id AND p.job_id=old.root_job_id
   LEFT JOIN workflow_task_wait_recovery_inputs previous ON previous.workspace_id=old.workspace_id AND previous.run_id=old.run_id
    AND previous.root_job_id=old.root_job_id AND previous.video_task_id=e.video_task_id
   LEFT JOIN LATERAL workflow_task_wait_recovery_origin(e.workspace_id,previous.run_id,previous.root_job_id) origin
    ON j.kind='wait_recovery' AND c.quote_scope ? 'storyboard'
   WHERE c.workspace_id=wid AND c.run_id=run AND c.root_job_id=root
    AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND cycle.status IN ('failed','canceled','succeeded')
    AND old.id::text=c.quote_scope->'source'->>'graphId' AND old.plan_digest=c.quote_scope->'source'->>'planDigest'
    AND old.root_job_id::text=c.quote_scope->'source'->>'rootJobId' AND old.root_result_id::text=c.quote_scope->'source'->>'rootResultId'
    AND old.run_id::text=c.quote_scope->'source'->>'runId' AND old.current_cycle::text=c.quote_scope->'source'->>'cycle'
    AND j.kind=c.quote_scope->'source'->>'commandKind'
    AND (j.kind IN ('stage_start','storyboard_production') OR (j.kind='wait_recovery' AND (
     (c.quote_scope ? 'storyboard' AND NOT (origin.quote_scope ? 'storyboard')
      AND origin.quote_scope#>>'{source,commandKind}'='stage_start'
      AND origin.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
      AND origin.quote_scope#>>'{source,runId}'=c.quote_scope#>>'{storyboard,compilerRunId}')
     OR (c.quote_scope#>>'{remainder,0,capabilityCode}'=previous.quote_scope#>>'{remainder,0,capabilityCode}'
      AND CASE c.quote_scope->>'continuation' WHEN 'production' THEN c.quote_scope#>>'{remainder,0,capabilityCode}'='video.image_to_video'
       WHEN 'preview' THEN c.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate' ELSE false END))))
    AND COALESCE(p.id,previous.expiry_event_id,r.confirmation_id)::text=c.quote_scope->'source'->>'commandId'
    AND COALESCE(p.document_revision::text,previous.quote_scope#>>'{storyboard,revision}',previous.quote_scope#>>'{source,commandRevision}',r.project_revision::text)=c.quote_scope->'source'->>'commandRevision'
    AND COALESCE(p.document_digest,previous.quote_scope#>>'{storyboard,digest}',previous.quote_scope#>>'{source,commandDigest}','')=c.quote_scope->'source'->>'commandDigest'
    AND jsonb_array_length(c.quote_scope->'source'->'nodes')=old.node_count
    AND NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n
     JOIN workflow_jobs child ON child.workspace_id=n.workspace_id AND child.run_id=n.run_id AND child.id=n.job_id
     LEFT JOIN workflow_job_results result ON result.workspace_id=child.workspace_id AND result.run_id=child.run_id AND result.job_id=child.id
     LEFT JOIN workflow_dag_checkpoints checkpoint ON checkpoint.workspace_id=result.workspace_id AND checkpoint.result_id=result.id
     WHERE n.workspace_id=old.workspace_id AND n.graph_id=old.id AND n.cycle=e.cycle
      AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(c.quote_scope->'source'->'nodes') frozen
       WHERE frozen->>'key'=n.node_key AND frozen->>'jobId'=n.job_id::text AND frozen->>'state'=child.status
        AND COALESCE(frozen->>'resultId','')=COALESCE(result.id::text,'')
        AND ((child.status='succeeded' AND checkpoint.result_id IS NOT NULL
          AND frozen->'checkpoint'->>'ResultID'=checkpoint.result_id::text
          AND frozen->'checkpoint'->>'InputDigest'=checkpoint.input_digest
          AND frozen->'checkpoint'->>'SpecDigest'=checkpoint.spec_digest
          AND frozen->'checkpoint'->>'OutputDigest'=checkpoint.output_digest)
         OR (child.status IN ('failed','canceled','dependency_failed') AND frozen->'checkpoint' IS NULL)))));
$$;

CREATE OR REPLACE FUNCTION workflow_task_wait_recovery_plan_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE terms jsonb; valid boolean;
BEGIN
 SELECT c.quote_scope INTO terms FROM workflow_task_wait_recovery_inputs c
  WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.run_id AND c.root_job_id=NEW.root_job_id;
 IF NOT FOUND THEN RETURN NULL; END IF;

 IF NOT workflow_task_wait_recovery_source_matches(NEW.workspace_id,NEW.run_id,NEW.root_job_id) THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_SOURCE_INVALID';
 END IF;

 WITH approved AS (
  SELECT item->>'nodeKey' AS node_key FROM jsonb_array_elements(terms->'demand'->'nodes') item
 ), expected_nodes AS (
  SELECT n.node_key,CASE WHEN terms ? 'continuation' THEN n.kind ELSE 'wait_recovery_'||n.kind END AS kind,n.input_digest,n.spec_digest
   FROM workflow_dag_nodes n
   JOIN workflow_dag_cycle_nodes c ON c.workspace_id=n.workspace_id AND c.graph_id=n.graph_id AND c.node_key=n.node_key
   JOIN workflow_jobs j ON j.workspace_id=c.workspace_id AND j.run_id=c.run_id AND j.id=c.job_id
   WHERE NOT (terms ? 'storyboard') AND n.workspace_id=NEW.workspace_id AND n.graph_id=(terms->'source'->>'graphId')::uuid
    AND c.cycle=(terms->'source'->>'cycle')::bigint AND j.status IN ('failed','canceled','dependency_failed')
    AND (CASE terms->'source'->>'commandKind'
     WHEN 'stage_start' THEN n.kind='keyframe'
     WHEN 'storyboard_production' THEN n.kind IN ('compose','video')
     WHEN 'wait_recovery' THEN CASE terms->>'continuation'
      WHEN 'preview' THEN n.kind='wait_recovery_keyframe'
      WHEN 'production' THEN n.kind IN ('wait_recovery_video','wait_recovery_compose')
      ELSE false END
     ELSE false END)
  UNION ALL
  SELECT f->>'Key','wait_recovery_'||(f->>'Kind'),f->>'InputDigest',f->>'SpecDigest'
   FROM jsonb_array_elements(terms#>'{storyboard,plan,Nodes}') f
 ), actual_nodes AS (
  SELECT node_key,kind,input_digest,spec_digest FROM workflow_dag_nodes
   WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.id
 ), expected_edges AS (
  SELECT e.node_key,e.upstream_key FROM workflow_dag_edges e
   JOIN expected_nodes n ON n.node_key=e.node_key JOIN expected_nodes p ON p.node_key=e.upstream_key
   WHERE NOT (terms ? 'storyboard') AND e.workspace_id=NEW.workspace_id AND e.graph_id=(terms->'source'->>'graphId')::uuid
  UNION ALL
  SELECT f->>'Key',parent FROM jsonb_array_elements(terms#>'{storyboard,plan,Nodes}') f
   CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(NULLIF(f->'Parents','null'::jsonb),'[]'::jsonb)) parent
 ), actual_edges AS (
  SELECT node_key,upstream_key FROM workflow_dag_edges WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.id
 ), expected_plan AS (
  -- Match NormalizeDAGPlan's JSON field order and bytewise key order. All
  -- dynamic values are ASCII keys, kinds or digests without whitespace.
  SELECT regexp_replace(json_build_object('Nodes',json_agg(json_build_object(
   'Key',n.node_key,'Kind',n.kind,'InputDigest',n.input_digest,'SpecDigest',n.spec_digest,
   'Parents',COALESCE((SELECT json_agg(e.upstream_key ORDER BY e.upstream_key COLLATE "C")
    FROM expected_edges e WHERE e.node_key=n.node_key),'[]'::json)) ORDER BY n.node_key COLLATE "C"))::text,'[[:space:]]','','g') AS payload
   FROM expected_nodes n
 )
 SELECT EXISTS(SELECT 1 FROM approved)
  AND (NOT (terms ? 'storyboard') OR (
   (SELECT count(*) FROM expected_nodes WHERE node_key='compose' AND kind='wait_recovery_compose')=1
   AND (SELECT count(*) FROM expected_nodes)=(SELECT count(*)+1 FROM approved)
   AND NOT EXISTS(SELECT 1 FROM expected_nodes n WHERE n.node_key<>'compose' AND n.kind<>'wait_recovery_video')
   AND NOT EXISTS(SELECT 1 FROM expected_edges e WHERE e.node_key<>'compose')
   AND (SELECT count(*) FROM expected_edges)=(SELECT count(*) FROM approved)
   AND jsonb_array_length(terms#>'{storyboard,snapshot,content,shots}')=(SELECT count(*) FROM approved)
   AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{storyboard,snapshot,content,shots}') WITH ORDINALITY AS shots(shot,n)
     WHERE NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{demand,nodes}') d
      WHERE d->>'nodeKey'='video_'||(shots.n-1)::text AND d->>'itemKey'=shots.shot->>'id'))))
  AND NOT EXISTS(SELECT node_key FROM approved EXCEPT SELECT node_key FROM expected_nodes WHERE kind<>'wait_recovery_compose')
  AND NOT EXISTS(SELECT node_key FROM expected_nodes WHERE kind<>'wait_recovery_compose' EXCEPT SELECT node_key FROM approved)
  AND NOT EXISTS(SELECT * FROM expected_nodes EXCEPT SELECT * FROM actual_nodes)
  AND NOT EXISTS(SELECT * FROM actual_nodes EXCEPT SELECT * FROM expected_nodes)
  AND NOT EXISTS(SELECT * FROM expected_edges EXCEPT SELECT * FROM actual_edges)
  AND NOT EXISTS(SELECT * FROM actual_edges EXCEPT SELECT * FROM expected_edges)
  AND EXISTS(SELECT 1 FROM expected_plan WHERE encode(sha256(convert_to(payload,'UTF8')),'hex')=NEW.plan_digest)
 INTO valid;
 IF NOT valid THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_PLAN_INVALID'; END IF;
 RETURN NULL;
END $$;


CREATE OR REPLACE FUNCTION media_production_range_source() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 scope jsonb; expected jsonb; sample boolean; recovered_unit uuid;
BEGIN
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
