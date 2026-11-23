-- Source capability proof is stable before generation. Exact request proof,
-- including a newly generated first frame, remains immutable on each attempt.
-- Historical empty source proofs and legacy exact authorities are not backfilled.
ALTER TABLE ai_attempts ADD COLUMN execution_source_digest text NOT NULL DEFAULT ''
 CHECK(execution_source_digest='' OR (execution_source_digest ~ '^[a-f0-9]{64}$' AND execution_source_digest<>repeat('0',64))),
 ADD CONSTRAINT ai_execution_source_requires_request_proof CHECK(execution_source_digest='' OR (execution_verification_id IS NOT NULL AND execution_constraints_digest<>'' AND execution_constraints_digest<>repeat('0',64)));

CREATE OR REPLACE FUNCTION ai_repair_execution_authority_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE b ai_execution_budgets; used_calls bigint;used_micros bigint;stage jsonb;cost bigint;total bigint:=0;
BEGIN
 SELECT * INTO STRICT b FROM ai_execution_budgets WHERE reference=NEW.budget_reference FOR UPDATE;
 SELECT b.initial_calls+count(*),b.initial_micros+COALESCE(sum(micros),0) INTO used_calls,used_micros FROM ai_execution_reservations WHERE budget_reference=b.reference;
 IF b.limit_micros>50000000 OR b.account_slots<>1 OR b.profile_digest='' OR used_calls<>NEW.expected_calls OR used_micros<>NEW.expected_micros THEN
  RAISE EXCEPTION 'AI_REPAIR_BUDGET_SOURCE_MISMATCH';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM workflow_runs r JOIN workflow_platform_repair_commands c ON c.workspace_id=r.workspace_id AND c.run_id=r.id AND c.repair_id=r.repair_id
  WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.run_id AND r.repair_id=NEW.repair_id AND r.video_task_id=NEW.video_task_id AND r.request_id=NEW.request_id
   AND r.billing_unit_id=NEW.unit_id AND r.funding_kind='platform_repair' AND c.compiler_rule=NEW.compiler_rule)
 OR (SELECT count(*) FROM billing_platform_repair_stages s JOIN creation_stage_outputs o ON o.workspace_id=s.workspace_id AND o.id=s.source_output_id
  JOIN ai_execution_reservations original ON original.workspace_id=o.workspace_id AND original.attempt_id=o.attempt_id
  WHERE s.workspace_id=NEW.workspace_id AND s.request_id=NEW.repair_id AND s.unit_id=NEW.unit_id AND original.budget_reference=NEW.budget_reference)<>2 THEN
  RAISE EXCEPTION 'AI_REPAIR_AUTHORITY_SOURCE_MISMATCH';
 END IF;
 FOR stage IN SELECT value FROM jsonb_array_elements(NEW.document->'Stages') LOOP
  cost:=(stage->>'MaxMicros')::bigint;
  IF cost IS NULL OR cost<1 OR cost>b.limit_micros-total OR NOT (
    (COALESCE(stage->>'ConstraintSourceDigest','')='' AND COALESCE(stage->>'ConstraintsDigest','') ~ '^[a-f0-9]{64}$' AND stage->>'ConstraintsDigest'<>repeat('0',64))
    OR (COALESCE(stage->>'ConstraintsDigest','')='' AND COALESCE(stage->>'ConstraintSourceDigest','') ~ '^[a-f0-9]{64}$' AND stage->>'ConstraintSourceDigest'<>repeat('0',64))
   ) THEN RAISE EXCEPTION 'AI_REPAIR_STAGE_INVALID';END IF;
  total:=total+cost;
  IF NOT EXISTS(SELECT 1 FROM platform_catalog_verifications v
   JOIN platform_capability_versions cv ON cv.id=(stage->'Selection'->>'CapabilityVersionID')::uuid AND cv.capability_id=(stage->'Selection'->>'CapabilityID')::uuid
   JOIN platform_capability_tier_versions tv ON tv.id=(stage->'Selection'->>'TierVersionID')::uuid AND tv.tier_id=(stage->'Selection'->>'TierID')::uuid
   WHERE v.id=(stage->>'VerificationID')::uuid AND v.state='verified' AND cv.state='published' AND tv.state='published'
    AND v.capability_code=stage->'Selection'->>'CapabilityCode' AND v.provider=b.provider AND v.account_ref=b.account_ref AND v.region=b.region
    AND stage->'Selection'->>'Provider'=b.provider AND stage->'Selection'->>'AccountRef'=b.account_ref AND stage->'Selection'->>'Region'=b.region
    AND v.model=stage->'Selection'->>'Model' AND v.input_spec @> cv.spec AND v.output_spec @> cv.spec AND v.input_spec @> tv.spec AND v.output_spec @> tv.spec
    AND ((v.object_kind='capability' AND v.object_id=cv.capability_id) OR (v.object_kind='route' AND (v.object_id=(stage->'Selection'->>'RouteID')::uuid OR v.object_id=(stage->'Selection'->>'RouteVersionID')::uuid)))) THEN
   RAISE EXCEPTION 'AI_REPAIR_STAGE_PROOF_MISMATCH';
  END IF;
 END LOOP;
 IF used_micros>b.limit_micros-total THEN RAISE EXCEPTION 'AI_EXECUTION_BUDGET_EXHAUSTED';END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION ai_repair_execution_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE authority ai_repair_execution_authorities;attempt ai_attempts;stage jsonb;selection jsonb;
BEGIN
 SELECT * INTO STRICT authority FROM ai_repair_execution_authorities WHERE workspace_id=NEW.workspace_id AND repair_id=NEW.repair_id;
 PERFORM 1 FROM ai_execution_budgets WHERE reference=authority.budget_reference FOR UPDATE;
 SELECT * INTO STRICT attempt FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id;
 SELECT value INTO stage FROM jsonb_array_elements(authority.document->'Stages') WHERE value->'Selection'->>'CapabilityCode'=NEW.capability_code;
 selection:=jsonb_build_object('CapabilityID',attempt.capability_id::text,'CapabilityVersionID',attempt.capability_version_id::text,'CapabilityCode',attempt.capability_code,
  'TierID',attempt.tier_id::text,'TierVersionID',attempt.tier_version_id::text,'AssignmentID',attempt.assignment_id::text,'AssignmentVersionID',attempt.assignment_version_id::text,
  'RouteID',attempt.route_id::text,'RouteVersionID',attempt.route_version_id::text,'Provider',attempt.provider,'Model',attempt.model,'AccountRef',attempt.account_ref,'Region',attempt.region);
 IF stage IS NULL OR stage->'Selection' IS DISTINCT FROM selection OR attempt.run_id<>authority.run_id OR attempt.billing_unit_id<>authority.unit_id OR attempt.attempt_number<>1
  OR attempt.compilation_rule<>authority.compiler_rule OR attempt.compilation_digest='' OR attempt.execution_verification_id::text IS DISTINCT FROM stage->>'VerificationID'
  OR (COALESCE(stage->>'ConstraintSourceDigest','')<>'' AND
    (attempt.execution_source_digest IS DISTINCT FROM stage->>'ConstraintSourceDigest' OR attempt.execution_constraints_digest='' OR attempt.execution_constraints_digest=repeat('0',64)))
  OR (COALESCE(stage->>'ConstraintSourceDigest','')='' AND attempt.execution_constraints_digest IS DISTINCT FROM stage->>'ConstraintsDigest')
  OR NOT EXISTS(SELECT 1 FROM ai_execution_control_status c WHERE c.workspace_id=NEW.workspace_id AND c.attempt_id=NEW.attempt_id
   AND c.item_key=authority.repair_id::text AND c.budget_reference=authority.budget_reference AND c.admitted_at IS NOT NULL AND c.close_reason='' AND NOT c.cancel_requested)
  OR NOT EXISTS(SELECT 1 FROM workflow_jobs j WHERE j.workspace_id=attempt.workspace_id AND j.run_id=attempt.run_id AND j.id=attempt.job_id
   AND ((NEW.capability_code='image.generate' AND j.kind='keyframe') OR (NEW.capability_code='video.image_to_video' AND j.kind='video'))) THEN
  RAISE EXCEPTION 'AI_REPAIR_ATTEMPT_SCOPE_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
