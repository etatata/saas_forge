-- A covered replacement inherits its original immutable Credits quantity.
-- Native seconds are separate facts: compare them to the exact source attempt,
-- not to a quantity whose frozen unit can be shot/request/call/unit.
-- Keep the source, publication, control, materialization and zero-money guards;
-- do not rewrite previously completed settlements or change migration 0106.
-- Covered replacements are zero-delta completion facts of the original unit.
-- Identify them by output, authorization OR actual repair publication/proof.
CREATE OR REPLACE FUNCTION billing_repair_completion_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind<>'complete' OR NOT (
  EXISTS(SELECT 1 FROM billing_platform_repair_stages s WHERE s.workspace_id=NEW.workspace_id AND s.id::text=NEW.document->'Fact'->>'AuthorizationID')
  OR EXISTS(SELECT 1 FROM creation_stage_outputs o JOIN workflow_runs r ON r.workspace_id=o.workspace_id AND r.id=o.run_id
   LEFT JOIN creation_stage_publications p ON p.workspace_id=o.workspace_id AND p.output_id=o.id
   WHERE o.workspace_id=NEW.workspace_id AND r.funding_kind='platform_repair'
    AND (o.id::text=NEW.document->'Fact'->>'OutputID' OR p.result_id::text=NEW.document->'Fact'->>'ProofID' OR p.result_id=NEW.id))
 ) THEN RETURN NEW; END IF;
 -- Match the publication's canonical action/result, then re-read control state
 -- after any native/control writer holding this attempt has committed.
 PERFORM 1 FROM ai_attempts attempt JOIN creation_stage_outputs output ON output.workspace_id=attempt.workspace_id AND output.attempt_id=attempt.id
  JOIN creation_stage_publications publication ON publication.workspace_id=output.workspace_id AND publication.output_id=output.id
  JOIN workflow_runs run ON run.workspace_id=output.workspace_id AND run.id=output.run_id
  WHERE output.workspace_id=NEW.workspace_id AND publication.result_id=NEW.id AND run.funding_kind='platform_repair' FOR KEY SHARE OF attempt;
 IF NEW.charged<>0 OR NEW.released<>0 OR NEW.returned<>0 OR NEW.waived_credits<>0
 OR NEW.charge_ledger_id IS NOT NULL OR NEW.release_ledger_id IS NOT NULL OR NEW.return_ledger_id IS NOT NULL
 OR NEW.document->>'MeteredQuantity' IS DISTINCT FROM '0'
 OR NEW.document->'Fact'->>'Reason' IS DISTINCT FROM 'quality_repair'
 OR NEW.document->'Fact'->>'Credits' IS DISTINCT FROM '0'
 OR NEW.document->'Fact'->>'PolicyVersion' IS DISTINCT FROM 'credits-policy-m1-internal-r3-cumulative-v1'
 OR NOT EXISTS(
  SELECT 1 FROM creation_stage_outputs o
  JOIN creation_stage_publications publication ON publication.workspace_id=o.workspace_id AND publication.output_id=o.id AND publication.job_id=o.job_id
  JOIN workflow_job_results result ON result.workspace_id=o.workspace_id AND result.id=publication.result_id AND result.run_id=o.run_id AND result.job_id=o.job_id AND result.status='succeeded'
  JOIN workflow_runs run ON run.workspace_id=o.workspace_id AND run.id=o.run_id AND run.funding_kind='platform_repair'
  JOIN workflow_platform_repair_commands command ON command.workspace_id=run.workspace_id AND command.run_id=run.id AND command.repair_id=run.repair_id
  JOIN creation_task_repair_origins origin ON origin.workspace_id=run.workspace_id AND origin.id=run.repair_id
  JOIN billing_platform_repair_stages stage ON stage.workspace_id=origin.workspace_id AND stage.request_id=origin.id
  JOIN billing_settlement_actions original ON original.workspace_id=stage.workspace_id AND original.id=stage.original_action_id AND original.unit_id=stage.unit_id AND original.line_key=stage.line_key
  JOIN ai_attempts attempt ON attempt.workspace_id=o.workspace_id AND attempt.id=o.attempt_id AND attempt.run_id=o.run_id AND attempt.job_id=o.job_id
  JOIN platform_capability_tier_versions tier ON tier.id=attempt.tier_version_id
  JOIN ai_repair_execution_consumptions used ON used.workspace_id=attempt.workspace_id AND used.attempt_id=attempt.id AND used.repair_id=run.repair_id AND used.capability_code=stage.capability_code
  JOIN ai_repair_execution_authorities authority ON authority.workspace_id=used.workspace_id AND authority.repair_id=used.repair_id AND authority.run_id=run.id
  JOIN ai_execution_control_status control ON control.workspace_id=attempt.workspace_id AND control.attempt_id=attempt.id
  JOIN ai_native_usage usage ON usage.workspace_id=attempt.workspace_id AND usage.attempt_id=attempt.id AND usage.capability_code=stage.capability_code
  JOIN creation_repair_frame_materializations frame ON frame.workspace_id=run.workspace_id AND frame.repair_id=run.repair_id AND frame.run_id=run.id
  JOIN file_versions frame_version ON frame_version.workspace_id=frame.workspace_id AND frame_version.id=frame.frame_version_id AND frame_version.state='ready'
  JOIN file_versions version ON version.workspace_id=o.workspace_id AND version.id=o.file_version_id AND version.file_id=o.file_id AND version.state='ready'
  WHERE o.workspace_id=NEW.workspace_id AND o.id::text=NEW.document->'Fact'->>'OutputID'
   AND publication.result_id=NEW.id AND publication.result_id::text=NEW.document->'Fact'->>'ProofID'
   AND o.item_key=command.snapshot#>>'{content,shots,0,id}'
   AND o.digest=NEW.document->'Fact'->>'OutputDigest'
   AND origin.child_task_id=o.task_id AND origin.child_request_id=o.request_id AND origin.project_id=o.project_id
   AND stage.id::text=NEW.document->'Fact'->>'AuthorizationID' AND stage.source_task_id=origin.source_task_id AND stage.source_digest=origin.scope_digest
   AND stage.unit_id=NEW.unit_id AND stage.unit_id=run.billing_unit_id AND stage.line_key=NEW.line_key
   AND stage.logical_unit_id::text=NEW.document->'Fact'->>'LogicalUnitID' AND stage.repair_scope_id::text=NEW.document->'Fact'->>'RepairScopeID'
   AND stage.original_action_id::text=NEW.document->'Fact'->>'OriginalActionID' AND stage.quantity=NEW.document->'Fact'->>'Quantity'
   AND original.kind='complete' AND original.document->'Fact'->>'LogicalUnitID'=stage.logical_unit_id::text
   AND original.document->'Fact'->>'RepairScopeID'=stage.repair_scope_id::text AND original.document->'Fact'->>'Quantity'=stage.quantity
   AND original.document->'Fact'->>'OutputID'=stage.source_output_id::text AND original.document->>'MeteredQuantity'<>'0'
   AND attempt.attempt_number=1 AND attempt.billing_unit_id=NEW.unit_id AND attempt.capability_code=stage.capability_code
   AND control.item_key=run.repair_id::text AND control.admitted_at IS NOT NULL AND control.close_reason=''
   AND NOT control.cancel_requested AND NOT control.business_timed_out AND control.native_state='succeeded'
   AND version.sha256=o.digest AND version.byte_size=o.byte_size AND version.media->>'contentType'=o.content_type
   AND (version.media->>'width')::integer=o.width AND (version.media->>'height')::integer=o.height
   AND ((o.kind='keyframe' AND stage.capability_code='image.generate' AND usage.image_count=1 AND stage.quantity='1'
     AND frame.frame_output_id=o.id AND frame.frame_version_id=o.file_version_id AND frame.frame_sha256=o.digest)
    OR (o.kind='video' AND stage.capability_code='video.image_to_video' AND usage.video_count=1 AND EXISTS(
     SELECT 1 FROM creation_stage_outputs source_output
     JOIN ai_attempts source_attempt ON source_attempt.workspace_id=source_output.workspace_id AND source_attempt.id=source_output.attempt_id
      AND source_attempt.job_id=source_output.job_id AND source_attempt.run_id=source_output.run_id AND source_attempt.billing_unit_id=stage.unit_id AND source_attempt.capability_code=stage.capability_code
     JOIN ai_native_usage source_usage ON source_usage.workspace_id=source_attempt.workspace_id AND source_usage.attempt_id=source_attempt.id AND source_usage.capability_code=stage.capability_code
     WHERE source_output.workspace_id=stage.workspace_id AND source_output.id=stage.source_output_id AND source_output.task_id=stage.source_task_id
      AND source_usage.video_seconds=usage.video_seconds)
     AND usage.resolution_tier=720 AND COALESCE(tier.spec->>'providerResolutionTier',tier.spec->>'resolution')='720P'
     AND o.duration_ms>=(command.snapshot#>>'{content,shots,0,endMs}')::bigint-(command.snapshot#>>'{content,shots,0,startMs}')::bigint
     AND o.duration_ms<=usage.video_seconds*1000+1000
     AND round((version.media->>'durationSeconds')::numeric*1000)=o.duration_ms
     AND (SELECT count(*) FROM jsonb_array_elements(attempt.reference_bindings) binding WHERE binding->>'role'='first_frame')=1
     AND EXISTS(SELECT 1 FROM jsonb_array_elements(attempt.reference_bindings) binding
      WHERE binding->>'role'='first_frame' AND binding->>'kind'='file' AND binding->>'entityId'=frame_version.file_id::text AND binding->>'mediaKind'='image'
       AND binding->>'versionId'=frame.frame_version_id::text AND binding->>'fileVersionId'=frame.frame_version_id::text AND binding->>'digest'=frame.frame_sha256)))
 ) THEN RAISE EXCEPTION 'BILLING_REPAIR_COMPLETION_SOURCE_INVALID'; END IF;
 RETURN NEW;
END $$;
