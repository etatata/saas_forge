-- The latest user wait anchors execution. The original video ledger release
-- anchors the amount, including when a paid replacement itself expires.
CREATE FUNCTION billing_paid_preview_video_release_event(wid uuid,budget uuid,root uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
 WITH RECURSIVE chain(expiry_id) AS (
  SELECT a.expiry_event_id FROM billing_marketing_preview_regenerations a
   WHERE a.workspace_id=wid AND a.budget_id=budget AND a.root_job_id=root
    AND a.funding_unit_id IS NOT NULL AND a.expiry_event_id IS NOT NULL
  UNION
  SELECT prior.expiry_event_id FROM chain link
   JOIN creation_task_outcome_events e ON e.workspace_id=wid AND e.id=link.expiry_id
   JOIN billing_marketing_preview_regenerations prior ON prior.workspace_id=e.workspace_id
    AND prior.video_task_id=e.video_task_id AND prior.budget_id=budget AND prior.root_job_id=e.scope_id
   WHERE prior.funding_unit_id IS NOT NULL AND prior.expiry_event_id IS NOT NULL
 )
 SELECT rel.expiry_event_id FROM chain
 JOIN billing_marketing_budgets b ON b.workspace_id=wid AND b.id=budget
 JOIN billing_task_wait_releases rel ON rel.workspace_id=b.workspace_id AND rel.budget_id=b.id
  AND rel.unit_id=b.base_unit_id AND rel.expiry_event_id=chain.expiry_id
 JOIN creation_task_outcome_events e ON e.workspace_id=rel.workspace_id AND e.id=rel.expiry_event_id AND e.video_task_id=b.video_task_id
 WHERE EXISTS(SELECT 1 FROM jsonb_array_elements(b.document->'lines') l
  WHERE l->>'key'=rel.line_key AND l->>'capabilityCode'='video.image_to_video')
 ORDER BY e.revision LIMIT 1
$$;

CREATE OR REPLACE FUNCTION workflow_task_wait_recovery_source_matches(wid uuid,run uuid,root uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.video_task_id=c.video_task_id AND e.id=c.expiry_event_id
   JOIN workflow_dags old ON old.workspace_id=e.workspace_id AND old.id::text=c.quote_scope#>>'{source,graphId}'
    AND old.current_cycle::text=c.quote_scope#>>'{source,cycle}'
   JOIN workflow_dag_cycles cycle ON cycle.workspace_id=old.workspace_id AND cycle.graph_id=old.id AND cycle.cycle=old.current_cycle
   JOIN workflow_runs r ON r.workspace_id=old.workspace_id AND r.id=old.run_id AND r.video_task_id=e.video_task_id AND r.project_id=c.project_id
   JOIN workflow_jobs j ON j.workspace_id=old.workspace_id AND j.run_id=old.run_id AND j.id=old.root_job_id
   LEFT JOIN billing_marketing_preview_regenerations expired_regeneration
    ON expired_regeneration.workspace_id=e.workspace_id AND expired_regeneration.video_task_id=e.video_task_id
    AND expired_regeneration.root_job_id=e.scope_id
   LEFT JOIN billing_marketing_preview_regenerations paid_preview ON paid_preview.workspace_id=e.workspace_id
    AND paid_preview.video_task_id=e.video_task_id AND paid_preview.root_job_id=old.root_job_id
    AND paid_preview.expiry_event_id IS NOT NULL AND paid_preview.funding_unit_id=r.billing_unit_id
    AND (paid_preview.expiry_event_id=e.id OR (old.root_job_id=e.scope_id AND old.current_cycle=e.cycle))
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
    AND ((NOT (c.quote_scope ? 'regenerationFallback') AND old.sample_continuation_id IS NULL AND old.root_job_id=e.scope_id AND old.current_cycle=e.cycle)
     OR (c.quote_scope->'regenerationFallback'='true'::jsonb AND c.quote_scope ? 'storyboard'
      AND expired_regeneration.source_root_job_id=old.root_job_id
      AND e.previous_status='failed' AND cycle.status='succeeded'
      AND j.kind IN ('stage_start','marketing_regeneration'))
     OR (c.quote_scope ? 'releasedPreviewRevision' AND c.quote_scope ? 'storyboard'
      AND paid_preview.kind='keyframe' AND cycle.status='succeeded' AND j.kind='marketing_regeneration')
     OR (continuation.id IS NOT NULL AND sample_graph.root_job_id=e.scope_id
      AND sample_graph.current_cycle::text=continuation.document#>>'{Source,SampleCycle}'
      AND e.cycle-sample_graph.current_cycle=old.current_cycle
      AND continuation.plan_digest=old.plan_digest AND p.id=continuation.release_id
      AND continuation.document->'Source'=c.quote_scope#>'{storyboard,sample}'
      AND e.previous_status='failed' AND cycle.status IN ('failed','canceled')))
    AND (CASE WHEN continuation.id IS NOT NULL THEN 'sample_continuation' ELSE j.kind END)=c.quote_scope->'source'->>'commandKind'
    AND (continuation.id IS NOT NULL OR j.kind IN ('stage_start','storyboard_production') OR (j.kind='marketing_regeneration' AND c.quote_scope ? 'storyboard') OR (j.kind='wait_recovery' AND (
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
   AND next.scope_id=j.id AND (next.resume_expiry_event_id=e.id OR
    (u.scope ? 'releasedPreviewRevision' AND next.resume_expiry_event_id IS NULL))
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
     AND p.unit_id=original.base_unit_id
     AND ((u.scope ? 'releasedPreviewRevision' AND old_scope.command_kind='marketing_regeneration'
        AND e.previous_status IN ('failed','awaiting_confirmation'))
      OR (NOT (u.scope ? 'releasedPreviewRevision') AND NOT (u.scope ? 'regenerationFallback') AND e.previous_status='awaiting_confirmation'
       AND u.scope#>>'{source,commandKind}'=old_scope.command_kind)
      OR (u.scope->'regenerationFallback'='true'::jsonb AND old_scope.command_kind='marketing_regeneration' AND e.previous_status='failed'))
     AND ((u.scope ? 'releasedPreviewRevision'
       AND p.expiry_event_id=billing_paid_preview_video_release_event(r.workspace_id,original.id,(u.scope#>>'{source,rootJobId}')::uuid)
       AND EXISTS(SELECT 1 FROM billing_marketing_preview_regenerations paid
        JOIN workflow_runs compiler ON compiler.workspace_id=paid.workspace_id AND compiler.video_task_id=paid.video_task_id
        JOIN creation_task_outcome_events approved ON approved.workspace_id=paid.workspace_id AND approved.video_task_id=paid.video_task_id
         AND approved.scope_id=paid.root_job_id AND approved.revision::text=u.scope->>'releasedPreviewRevision'
        JOIN creation_task_outcome_outbox published ON published.event_id=approved.id
        WHERE paid.workspace_id=r.workspace_id AND paid.video_task_id=r.video_task_id AND paid.kind='keyframe'
         AND paid.root_job_id::text=u.scope#>>'{source,rootJobId}' AND paid.expiry_event_id IS NOT NULL AND paid.funding_unit_id IS NOT NULL
         AND approved.status='awaiting_confirmation' AND approved.cycle::text=u.scope#>>'{source,cycle}'
         AND ((paid.expiry_event_id=e.id AND approved.revision+1=next.revision AND next.previous_status=approved.status
           AND next.resume_expiry_event_id IS NULL)
          OR (paid.root_job_id=e.scope_id AND approved.cycle=e.cycle AND approved.revision+1=e.revision
           AND e.previous_status=approved.status AND next.resume_expiry_event_id=e.id
           AND next.revision=e.revision+1 AND next.previous_status=e.status))
         AND compiler.id::text=u.scope#>>'{storyboard,compilerRunId}' AND compiler.billing_unit_id=original.base_unit_id
         AND compiler.request_id=r.request_id AND compiler.project_id=r.project_id))
      OR (NOT (u.scope ? 'releasedPreviewRevision') AND old_scope.command_kind IN ('stage_start','marketing_regeneration') AND p.expiry_event_id=e.id AND NOT (u.scope->'storyboard' ? 'compilerRunId'))
      OR (old_scope.command_kind='wait_recovery' AND p.expiry_event_id=origin.expiry_event_id
       AND NOT (origin.quote_scope ? 'storyboard') AND origin.quote_scope#>>'{source,commandKind}'='stage_start'
       AND origin.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
       AND origin.quote_scope#>>'{source,runId}'=u.scope#>>'{storyboard,compilerRunId}'
       AND EXISTS(SELECT 1 FROM workflow_runs source WHERE source.workspace_id=r.workspace_id
        AND source.id::text=u.scope#>>'{storyboard,compilerRunId}' AND source.billing_unit_id=original.base_unit_id
        AND source.video_task_id=r.video_task_id AND source.request_id=r.request_id AND source.project_id=r.project_id)
       AND EXISTS(SELECT 1 FROM billing_task_wait_release_progress closed WHERE closed.expiry_event_id=e.id AND closed.completed_at IS NOT NULL)))
     AND EXISTS(SELECT 1 FROM creation_task_waits w
      WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id AND w.video_task_id=e.video_task_id
       AND w.scope_id=e.scope_id AND w.cycle=e.cycle AND w.task_status=e.previous_status AND w.task_revision+1=e.revision
       AND ((w.kind='storyboard' AND NOT (u.scope ? 'regenerationFallback') AND EXISTS(
        SELECT 1 FROM workflow_dags g
        JOIN workflow_dag_cycles gc ON gc.workspace_id=g.workspace_id AND gc.graph_id=g.id AND gc.cycle=w.cycle
        WHERE g.workspace_id=w.workspace_id AND g.root_job_id=w.scope_id AND gc.status='succeeded'))
        OR (w.kind='recovery' AND (u.scope->'regenerationFallback'='true'::jsonb OR u.scope ? 'releasedPreviewRevision'))))
     AND (old_scope.command_kind<>'marketing_regeneration' OR workflow_task_wait_recovery_source_matches(r.workspace_id,r.id,j.id))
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
   AND next.status='queued' AND next.cycle=0
   AND ((NOT (u.scope ? 'releasedPreviewRevision') AND next.previous_status=e.status AND next.revision=e.revision+1)
    OR (u.scope ? 'releasedPreviewRevision' AND u.scope ? 'storyboard' AND NOT (u.scope ? 'regenerationFallback')
     AND (next.previous_status='awaiting_confirmation' OR next.resume_expiry_event_id=e.id)))
   AND EXISTS(SELECT 1 FROM creation_task_events q WHERE q.workspace_id=r.workspace_id AND q.run_id=r.id
    AND q.kind='stage_queued' AND q.actor_id=NEW.actor_id)
 ) THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
