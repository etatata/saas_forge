-- Match the original task wait and its separately numbered continuation DAG.
CREATE FUNCTION workflow_task_wait_sample_demand_matches(terms jsonb) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
 SELECT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{demand,nodes}'))
  AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{demand,nodes}') d
   WHERE NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{storyboard,snapshot,content,shots}') WITH ORDINALITY AS shots(shot,n)
    WHERE shots.n>(terms#>>'{storyboard,sample,Production,firstShotCount}')::bigint
     AND d->>'nodeKey'='video_'||(shots.n-1)::text AND d->>'itemKey'=shots.shot->>'id'));
$$;

CREATE OR REPLACE FUNCTION workflow_task_wait_recovery_source_matches(wid uuid,run uuid,root uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.video_task_id=c.video_task_id AND e.id=c.expiry_event_id
   JOIN workflow_dags old ON old.workspace_id=e.workspace_id AND old.id::text=c.quote_scope#>>'{source,graphId}'
    AND old.current_cycle::text=c.quote_scope#>>'{source,cycle}'
   JOIN workflow_dag_cycles cycle ON cycle.workspace_id=old.workspace_id AND cycle.graph_id=old.id AND cycle.cycle=old.current_cycle
   JOIN workflow_runs r ON r.workspace_id=old.workspace_id AND r.id=old.run_id AND r.video_task_id=e.video_task_id AND r.project_id=c.project_id
   JOIN workflow_jobs j ON j.workspace_id=old.workspace_id AND j.run_id=old.run_id AND j.id=old.root_job_id
   LEFT JOIN workflow_sample_continuations continuation ON continuation.workspace_id=old.workspace_id
    AND continuation.id=old.sample_continuation_id AND continuation.graph_id=old.id
    AND continuation.sample_job_id=old.root_job_id AND continuation.sample_result_id=old.root_result_id
   LEFT JOIN workflow_dags sample_graph ON sample_graph.workspace_id=continuation.workspace_id
    AND sample_graph.id=continuation.sample_graph_id AND sample_graph.run_id=old.run_id
   LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=old.workspace_id AND p.run_id=old.run_id
    AND p.job_id=COALESCE(sample_graph.root_job_id,old.root_job_id)
   LEFT JOIN workflow_task_wait_recovery_inputs previous ON previous.workspace_id=old.workspace_id AND previous.run_id=old.run_id
    AND previous.root_job_id=old.root_job_id AND previous.video_task_id=e.video_task_id
   LEFT JOIN LATERAL workflow_task_wait_recovery_origin(e.workspace_id,previous.run_id,previous.root_job_id) origin
    ON j.kind='wait_recovery' AND c.quote_scope ? 'storyboard'
   WHERE c.workspace_id=wid AND c.run_id=run AND c.root_job_id=root
    AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND cycle.status IN ('failed','canceled','succeeded')
    AND old.id::text=c.quote_scope->'source'->>'graphId' AND old.plan_digest=c.quote_scope->'source'->>'planDigest'
    AND old.root_job_id::text=c.quote_scope->'source'->>'rootJobId' AND old.root_result_id::text=c.quote_scope->'source'->>'rootResultId'
    AND old.run_id::text=c.quote_scope->'source'->>'runId' AND old.current_cycle::text=c.quote_scope->'source'->>'cycle'
    AND ((old.sample_continuation_id IS NULL AND old.root_job_id=e.scope_id AND old.current_cycle=e.cycle)
     OR (continuation.id IS NOT NULL AND sample_graph.root_job_id=e.scope_id
      AND sample_graph.current_cycle::text=continuation.document#>>'{Source,SampleCycle}'
      AND e.cycle-sample_graph.current_cycle=old.current_cycle
      AND continuation.plan_digest=old.plan_digest AND p.id=continuation.release_id
      AND continuation.document->'Source'=c.quote_scope#>'{storyboard,sample}'
      AND e.previous_status='failed' AND cycle.status IN ('failed','canceled')))
    AND (CASE WHEN continuation.id IS NOT NULL THEN 'sample_continuation' ELSE j.kind END)=c.quote_scope->'source'->>'commandKind'
    AND (continuation.id IS NOT NULL OR j.kind IN ('stage_start','storyboard_production') OR (j.kind='wait_recovery' AND (
     (c.quote_scope ? 'storyboard' AND NOT (origin.quote_scope ? 'storyboard')
      AND origin.quote_scope#>>'{source,commandKind}'='stage_start'
      AND origin.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
      AND origin.quote_scope#>>'{source,runId}'=c.quote_scope#>>'{storyboard,compilerRunId}')
     OR (c.quote_scope#>>'{remainder,0,capabilityCode}'=previous.quote_scope#>>'{remainder,0,capabilityCode}'
      AND CASE c.quote_scope->>'continuation' WHEN 'production' THEN c.quote_scope#>>'{remainder,0,capabilityCode}'='video.image_to_video'
       WHEN 'preview' THEN c.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate' ELSE false END))))
    AND COALESCE(continuation.id,p.id,previous.expiry_event_id,r.confirmation_id)::text=c.quote_scope->'source'->>'commandId'
    AND COALESCE(p.document_revision::text,previous.quote_scope#>>'{storyboard,revision}',previous.quote_scope#>>'{source,commandRevision}',r.project_revision::text)=c.quote_scope->'source'->>'commandRevision'
    AND COALESCE(p.document_digest,previous.quote_scope#>>'{storyboard,digest}',previous.quote_scope#>>'{source,commandDigest}','')=c.quote_scope->'source'->>'commandDigest'
    AND jsonb_array_length(c.quote_scope->'source'->'nodes')=old.node_count
    AND NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n
     JOIN workflow_jobs child ON child.workspace_id=n.workspace_id AND child.run_id=n.run_id AND child.id=n.job_id
     LEFT JOIN workflow_job_results result ON result.workspace_id=child.workspace_id AND result.run_id=child.run_id AND result.job_id=child.id
     LEFT JOIN workflow_dag_checkpoints checkpoint ON checkpoint.workspace_id=result.workspace_id AND checkpoint.result_id=result.id
     WHERE n.workspace_id=old.workspace_id AND n.graph_id=old.id AND n.cycle=old.current_cycle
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
     AND ((old_scope.command_kind IN ('stage_start','storyboard_production') AND NOT (u.scope ? 'continuation') AND p.unit_id=original.base_unit_id
       AND NOT EXISTS(SELECT 1 FROM workflow_storyboard_releases released
        WHERE released.workspace_id=old_scope.workspace_id AND released.job_id=old_scope.root_job_id
          AND (released.production_scope->>'firstEndMs')::bigint<(released.production_scope->>'durationMs')::bigint))
      OR (old_scope.command_kind='wait_recovery' AND u.scope->>'continuation'=old_scope.phase AND p.unit_id=previous.billing_unit_id
       AND u.scope#>>'{demand,lineKey}'=previous.quote_scope#>>'{demand,lineKey}'
       AND u.scope#>>'{remainder,0,capabilityCode}'=previous.quote_scope#>>'{remainder,0,capabilityCode}'
       AND CASE old_scope.phase WHEN 'production' THEN u.scope#>>'{remainder,0,capabilityCode}'='video.image_to_video'
        WHEN 'preview' THEN u.scope#>>'{remainder,0,capabilityCode}'='image.generate' ELSE false END))
     AND EXISTS(SELECT 1 FROM creation_task_waits w WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id
      AND w.video_task_id=e.video_task_id AND w.kind='recovery' AND w.task_status=e.previous_status AND w.task_revision+1=e.revision))
    OR (u.scope ? 'storyboard' AND NOT (u.scope->'storyboard' ? 'sample') AND NOT (u.scope ? 'continuation') AND old_scope.phase='preview' AND new_scope.phase='production'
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
      WHERE x->>'key'=p.line_key AND x->>'capabilityCode'='video.image_to_video'))
    OR (u.scope#>'{storyboard,sample}' IS NOT NULL AND NOT (u.scope ? 'continuation') AND new_scope.phase='production' AND old_scope.phase='production'
     AND old_scope.command_kind='storyboard_production'
     AND ((e.previous_status='running' AND u.scope#>>'{source,commandKind}'='storyboard_production')
      OR (e.previous_status='failed' AND u.scope#>>'{source,commandKind}'='sample_continuation'))
     AND p.expiry_event_id=e.id AND p.unit_id=original.base_unit_id
     AND u.scope#>>'{storyboard,sample,BudgetID}'=original.id::text AND u.scope#>>'{storyboard,production,unitId}'=p.unit_id::text
     AND u.scope#>>'{remainder,0,capabilityCode}'='video.image_to_video'
     AND workflow_task_wait_sample_demand_matches(u.scope)
     AND workflow_task_wait_recovery_source_matches(r.workspace_id,r.id,j.id)
     AND EXISTS(SELECT 1 FROM creation_task_waits w
      JOIN workflow_storyboard_releases released ON released.workspace_id=w.workspace_id AND released.job_id=w.scope_id
      JOIN workflow_dag_cycles gc ON gc.workspace_id=w.workspace_id
       AND gc.graph_id::text=u.scope#>>'{storyboard,sample,SampleGraphID}'
       AND gc.cycle::text=u.scope#>>'{storyboard,sample,SampleCycle}' AND gc.status='succeeded'
      JOIN work_versions sample ON sample.workspace_id=w.workspace_id AND sample.graph_id=gc.graph_id
       AND sample.run_id=released.run_id AND sample.video_task_id=w.video_task_id AND sample.node_key='compose_sample'
      JOIN work_version_outputs output ON output.workspace_id=sample.workspace_id AND output.work_version_id=sample.id AND output.cycle=gc.cycle
      JOIN work_version_axis_heads tech_head ON tech_head.workspace_id=sample.workspace_id AND tech_head.work_version_id=sample.id AND tech_head.stream='technical'
      JOIN work_version_assessment_events technical ON technical.workspace_id=sample.workspace_id AND technical.id=tech_head.event_id
       AND technical.technical_result_id=output.result_id AND technical.state='succeeded'
      JOIN work_version_axis_heads machine_head ON machine_head.workspace_id=sample.workspace_id AND machine_head.work_version_id=sample.id AND machine_head.stream='machine_review'
      JOIN work_version_assessment_events machine ON machine.workspace_id=sample.workspace_id AND machine.id=machine_head.event_id AND machine.state='passed'
      JOIN creation_storyboard_documents d ON d.workspace_id=w.workspace_id AND d.project_id=released.project_id
      WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id AND w.video_task_id=e.video_task_id AND w.scope_id=e.scope_id
       AND w.task_status=e.previous_status AND w.task_revision+1=e.revision
       AND ((w.kind='sample' AND e.previous_status='running' AND w.cycle=gc.cycle
         AND NOT EXISTS(SELECT 1 FROM workflow_sample_continuations c WHERE c.workspace_id=released.workspace_id AND c.release_id=released.id))
        OR (w.kind='recovery' AND e.previous_status='failed' AND w.cycle>gc.cycle))
       AND released.id::text=u.scope#>>'{storyboard,sample,ReleaseID}'
       AND released.production_scope=u.scope#>'{storyboard,production}'
       AND released.production_scope=u.scope#>'{storyboard,sample,Production}'
       AND (released.production_scope->>'firstEndMs')::bigint<(released.production_scope->>'durationMs')::bigint
       AND released.snapshot=d.document AND d.document=u.scope#>'{storyboard,snapshot}'
       AND released.document_revision::text=u.scope#>>'{storyboard,revision}' AND released.document_digest=u.scope#>>'{storyboard,digest}'
       AND sample.id::text=u.scope#>>'{storyboard,sample,SampleVersionID}' AND sample.spec_digest=u.scope#>>'{storyboard,sample,SpecDigest}'
       AND output.job_id::text=u.scope#>>'{storyboard,sample,SampleJobID}'
       AND output.result_id::text=u.scope#>>'{storyboard,sample,SampleResultID}'
       AND output.file_id::text=u.scope#>>'{storyboard,sample,Sample,FileID}'
       AND output.file_version_id::text=u.scope#>>'{storyboard,sample,Sample,VersionID}'
       AND output.file_sha256=u.scope#>>'{storyboard,sample,Sample,SHA256}'
       AND NOT EXISTS(SELECT 1 FROM work_version_axis_heads h JOIN work_version_assessment_events decision
        ON decision.workspace_id=h.workspace_id AND decision.id=h.event_id WHERE h.workspace_id=sample.workspace_id
         AND h.work_version_id=sample.id AND h.stream='manual_review' AND decision.state='rejected'))))
   AND next.previous_status=e.status AND next.status='queued' AND next.cycle=0 AND next.revision=e.revision+1
   AND EXISTS(SELECT 1 FROM creation_task_events q WHERE q.workspace_id=r.workspace_id AND q.run_id=r.id
    AND q.kind='stage_queued' AND q.actor_id=NEW.actor_id)
 ) THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;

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
   WHERE (NOT (terms ? 'storyboard') OR terms#>>'{source,commandKind}'='sample_continuation') AND n.workspace_id=NEW.workspace_id AND n.graph_id=(terms->'source'->>'graphId')::uuid
    AND c.cycle=(terms->'source'->>'cycle')::bigint AND j.status IN ('failed','canceled','dependency_failed')
    AND (CASE terms->'source'->>'commandKind'
     WHEN 'stage_start' THEN n.kind='keyframe'
     WHEN 'storyboard_production' THEN n.kind IN ('compose','video')
     WHEN 'sample_continuation' THEN n.kind IN ('compose','video')
     WHEN 'wait_recovery' THEN CASE terms->>'continuation'
      WHEN 'preview' THEN n.kind='wait_recovery_keyframe'
      WHEN 'production' THEN n.kind IN ('wait_recovery_video','wait_recovery_compose')
      ELSE false END
     ELSE false END)
  UNION ALL
  SELECT f->>'Key','wait_recovery_'||(f->>'Kind'),f->>'InputDigest',f->>'SpecDigest'
   FROM jsonb_array_elements(terms#>'{storyboard,plan,Nodes}') f
   WHERE terms#>>'{source,commandKind}'<>'sample_continuation'
 ), actual_nodes AS (
  SELECT node_key,kind,input_digest,spec_digest FROM workflow_dag_nodes
   WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.id
 ), expected_edges AS (
  SELECT e.node_key,e.upstream_key FROM workflow_dag_edges e
   JOIN expected_nodes n ON n.node_key=e.node_key JOIN expected_nodes p ON p.node_key=e.upstream_key
   WHERE (NOT (terms ? 'storyboard') OR terms#>>'{source,commandKind}'='sample_continuation') AND e.workspace_id=NEW.workspace_id AND e.graph_id=(terms->'source'->>'graphId')::uuid
  UNION ALL
  SELECT f->>'Key',parent FROM jsonb_array_elements(terms#>'{storyboard,plan,Nodes}') f
   CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(NULLIF(f->'Parents','null'::jsonb),'[]'::jsonb)) parent
   WHERE terms#>>'{source,commandKind}'<>'sample_continuation'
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
  AND (terms#>'{storyboard,sample}' IS NULL OR workflow_task_wait_sample_demand_matches(terms))
  AND (NOT (terms ? 'storyboard') OR terms#>>'{source,commandKind}'='sample_continuation' OR (
   (SELECT count(*) FROM expected_nodes WHERE node_key='compose' AND kind='wait_recovery_compose')=1
   AND (SELECT count(*) FROM expected_nodes)=(SELECT count(*)+1 FROM approved)
   AND NOT EXISTS(SELECT 1 FROM expected_nodes n WHERE n.node_key<>'compose' AND n.kind<>'wait_recovery_video')
   AND NOT EXISTS(SELECT 1 FROM expected_edges e WHERE e.node_key<>'compose')
   AND (SELECT count(*) FROM expected_edges)=(SELECT count(*) FROM approved)
   AND jsonb_array_length(terms#>'{storyboard,snapshot,content,shots}')=
    (SELECT count(*)+COALESCE((terms#>>'{storyboard,sample,Production,firstShotCount}')::bigint,0) FROM approved)
   AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{storyboard,snapshot,content,shots}') WITH ORDINALITY AS shots(shot,n)
     WHERE shots.n>COALESCE((terms#>>'{storyboard,sample,Production,firstShotCount}')::bigint,0)
      AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(terms#>'{demand,nodes}') d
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
