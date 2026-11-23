-- Wait release follows the funded scope. A recovered preview can adopt the original unused video proof exactly once.
CREATE OR REPLACE VIEW billing_task_wait_release_sources AS
 SELECT e.workspace_id,e.video_task_id,t.project_id,e.id AS expiry_event_id,o.occurred_at,b.id AS budget_id,b.base_unit_id,
  r.billing_unit_id AS funded_unit_id,
  CASE WHEN r.stage='wait_recovery' THEN u.quote_snapshot->'lines' ELSE b.document->'lines' END AS funded_lines
 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
 JOIN workflow_runs r ON r.workspace_id=s.workspace_id AND r.id=s.run_id
 JOIN billing_marketing_budgets b ON b.workspace_id=e.workspace_id AND b.video_task_id=e.video_task_id AND b.project_id=t.project_id
 JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id AND u.quote_status='confirmed'
 WHERE e.wait_id IS NOT NULL AND e.status='user_not_continued'
 AND (r.billing_unit_id=b.base_unit_id OR (r.stage='wait_recovery' AND EXISTS(
  SELECT 1 FROM workflow_task_wait_recovery_inputs c WHERE c.workspace_id=r.workspace_id AND c.run_id=r.id
   AND c.root_job_id=s.root_job_id AND c.billing_unit_id=r.billing_unit_id AND c.video_task_id=s.video_task_id)))
 AND (
  (t.outcome_revision=e.revision AND t.status=e.status AND t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle)
  OR EXISTS(SELECT 1 FROM creation_task_outcome_events resumed JOIN creation_task_outcome_outbox receipt ON receipt.event_id=resumed.id
   WHERE resumed.workspace_id=e.workspace_id AND resumed.video_task_id=e.video_task_id AND resumed.resume_expiry_event_id=e.id
    AND resumed.scope_id IS NOT NULL AND resumed.status='queued')
 );

CREATE OR REPLACE FUNCTION billing_task_wait_release_progress_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source billing_task_wait_release_sources;
BEGIN
 IF TG_OP='UPDATE' AND (OLD.expiry_event_id<>NEW.expiry_event_id OR OLD.completed_at IS NOT NULL) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_IMMUTABLE';
 END IF;
 SELECT * INTO source FROM billing_task_wait_release_sources WHERE expiry_event_id=NEW.expiry_event_id;
 IF NOT FOUND THEN RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_SOURCE_INVALID'; END IF;
 IF NEW.completed_at IS NOT NULL AND EXISTS(
  SELECT 1 FROM jsonb_array_elements(source.funded_lines) l WHERE NOT EXISTS(
   SELECT 1 FROM billing_settlement_actions a WHERE a.workspace_id=source.workspace_id AND a.unit_id=source.funded_unit_id
    AND a.line_key=l->>'key' AND a.kind='close')) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_LINES_OPEN';
 END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION billing_task_wait_release_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM billing_task_wait_release_sources s
  JOIN billing_settlement_actions a ON a.workspace_id=s.workspace_id AND a.unit_id=s.funded_unit_id
   AND a.id=NEW.action_id AND a.line_key=NEW.line_key
  WHERE s.workspace_id=NEW.workspace_id AND s.expiry_event_id=NEW.expiry_event_id
   AND s.budget_id=NEW.budget_id AND s.funded_unit_id=NEW.unit_id
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(s.funded_lines) l WHERE l->>'key'=NEW.line_key)
   AND a.kind='close' AND a.document->'Fact'->>'Reason'='unused'
   AND a.document->'Fact'->>'ProofID'=a.id::text AND a.id=billing_task_wait_release_action_id(s.expiry_event_id,NEW.line_key)) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_SOURCE_INVALID';
 END IF;
 RETURN NEW;
END $$;

CREATE UNIQUE INDEX billing_one_confirmed_recovery_per_release
 ON billing_units(workspace_id,(scope#>>'{remainder,0,CloseActionID}'))
 WHERE quote_status='confirmed' AND scope->>'kind'='marketing_wait_recovery';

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
     AND EXISTS(SELECT 1 FROM creation_task_waits w WHERE w.id=e.wait_id AND w.workspace_id=e.workspace_id
      AND w.video_task_id=e.video_task_id AND w.kind='recovery' AND w.task_status=e.previous_status AND w.task_revision+1=e.revision))
    OR (u.scope ? 'storyboard' AND old_scope.phase='preview' AND new_scope.phase='production'
     AND e.previous_status='awaiting_confirmation' AND u.scope#>>'{source,commandKind}'=old_scope.command_kind AND p.unit_id=original.base_unit_id
     AND ((old_scope.command_kind='stage_start' AND p.expiry_event_id=e.id AND NOT (u.scope->'storyboard' ? 'compilerRunId'))
      OR (old_scope.command_kind='wait_recovery' AND p.expiry_event_id=previous.expiry_event_id
       AND NOT (previous.quote_scope ? 'storyboard') AND previous.quote_scope#>>'{source,commandKind}'='stage_start'
       AND previous.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
       AND previous.quote_scope#>>'{source,runId}'=u.scope#>>'{storyboard,compilerRunId}'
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
   WHERE c.workspace_id=wid AND c.run_id=run AND c.root_job_id=root
    AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND cycle.status IN ('failed','canceled','succeeded')
    AND old.id::text=c.quote_scope->'source'->>'graphId' AND old.plan_digest=c.quote_scope->'source'->>'planDigest'
    AND old.root_job_id::text=c.quote_scope->'source'->>'rootJobId' AND old.root_result_id::text=c.quote_scope->'source'->>'rootResultId'
    AND old.run_id::text=c.quote_scope->'source'->>'runId' AND old.current_cycle::text=c.quote_scope->'source'->>'cycle'
    AND j.kind=c.quote_scope->'source'->>'commandKind'
    AND (j.kind IN ('stage_start','storyboard_production') OR (j.kind='wait_recovery' AND c.quote_scope ? 'storyboard'
     AND NOT (previous.quote_scope ? 'storyboard') AND previous.quote_scope#>>'{source,commandKind}'='stage_start'
     AND previous.quote_scope#>>'{remainder,0,capabilityCode}'='image.generate'
     AND previous.quote_scope#>>'{source,runId}'=c.quote_scope#>>'{storyboard,compilerRunId}'))
    AND COALESCE(p.id,previous.expiry_event_id,r.confirmation_id)::text=c.quote_scope->'source'->>'commandId'
    AND COALESCE(p.document_revision::text,previous.quote_scope#>>'{source,commandRevision}',r.project_revision::text)=c.quote_scope->'source'->>'commandRevision'
    AND COALESCE(p.document_digest,previous.quote_scope#>>'{source,commandDigest}','')=c.quote_scope->'source'->>'commandDigest'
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
