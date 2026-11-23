-- Scoped native authority adds no ordinary call cap and rewrites no budget.
ALTER TABLE ops_platform_repair_requests ADD CONSTRAINT ops_repair_native_source_identity UNIQUE(workspace_id,id,scope_digest);
CREATE TABLE ai_repair_execution_authorities(
 workspace_id uuid NOT NULL,repair_id uuid NOT NULL,video_task_id uuid NOT NULL,request_id uuid NOT NULL,run_id uuid NOT NULL,unit_id uuid NOT NULL,
 budget_reference text NOT NULL REFERENCES ai_execution_budgets(reference),
 profile_digest text NOT NULL CHECK(profile_digest ~ '^[a-f0-9]{64}$' AND profile_digest<>repeat('0',64)),
 source_digest text NOT NULL CHECK(source_digest ~ '^[a-f0-9]{64}$' AND source_digest<>repeat('0',64)),
 compiler_rule text NOT NULL CHECK(compiler_rule='shot-compiler-v1'),
 expected_calls bigint NOT NULL CHECK(expected_calls>=0 AND expected_calls<=1000000),
 expected_micros bigint NOT NULL CHECK(expected_micros>=0 AND expected_micros<=50000000),
 document jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,repair_id),UNIQUE(workspace_id,run_id),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES workflow_platform_repair_commands(workspace_id,repair_id),
 FOREIGN KEY(workspace_id,repair_id,source_digest) REFERENCES ops_platform_repair_requests(workspace_id,id,scope_digest),
 FOREIGN KEY(workspace_id,video_task_id,request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 FOREIGN KEY(workspace_id,run_id,unit_id) REFERENCES workflow_runs(workspace_id,id,billing_unit_id),
 CHECK(COALESCE(document->>'ID'=repair_id::text AND document->>'WorkspaceID'=workspace_id::text
  AND document->>'TaskID'=video_task_id::text AND document->>'RequestID'=request_id::text AND document->>'RunID'=run_id::text
  AND document->>'UnitID'=unit_id::text AND document->>'Reference'=budget_reference AND document->>'ProfileDigest'=profile_digest
  AND document->>'SourceDigest'=source_digest AND document->>'CompilerRule'=compiler_rule
  AND (document->>'ExpectedCalls')::bigint=expected_calls AND (document->>'ExpectedMicros')::bigint=expected_micros
  AND jsonb_array_length(document->'Stages')=2
  AND document->'Stages'->0->'Selection'->>'CapabilityCode'='image.generate'
  AND document->'Stages'->1->'Selection'->>'CapabilityCode'='video.image_to_video',false))
);
CREATE TABLE ai_repair_execution_consumptions(
 workspace_id uuid NOT NULL,repair_id uuid NOT NULL,attempt_id uuid NOT NULL,
 capability_code text NOT NULL CHECK(capability_code IN ('image.generate','video.image_to_video')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,attempt_id),UNIQUE(workspace_id,repair_id,capability_code),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES ai_repair_execution_authorities(workspace_id,repair_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_execution_reservations(workspace_id,attempt_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE FUNCTION ai_repair_execution_authority_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
  IF cost IS NULL OR cost<1 OR cost>b.limit_micros-total OR (stage->>'ConstraintsDigest') !~ '^[a-f0-9]{64}$' OR (stage->>'ConstraintsDigest')=repeat('0',64) THEN RAISE EXCEPTION 'AI_REPAIR_STAGE_INVALID';END IF;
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
CREATE TRIGGER ai_repair_execution_authority_integrity BEFORE INSERT ON ai_repair_execution_authorities FOR EACH ROW EXECUTE FUNCTION ai_repair_execution_authority_guard();

-- The original billing unit is intentionally reused, so a repair's control
-- item must be its own authority identity, never an ordinary shot key.
CREATE FUNCTION ai_repair_execution_control_entry_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM ai_attempts a JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.id=a.run_id
  WHERE a.workspace_id=NEW.workspace_id AND a.id=NEW.attempt_id AND r.funding_kind='platform_repair' AND NEW.item_key IS DISTINCT FROM r.repair_id::text) THEN
  RAISE EXCEPTION 'AI_REPAIR_ATTEMPT_SCOPE_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_repair_execution_control_entry_integrity BEFORE INSERT ON ai_execution_control_entries FOR EACH ROW EXECUTE FUNCTION ai_repair_execution_control_entry_guard();

CREATE FUNCTION ai_repair_execution_consumption_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
  OR attempt.execution_constraints_digest IS DISTINCT FROM stage->>'ConstraintsDigest'
  OR NOT EXISTS(SELECT 1 FROM ai_execution_control_status c WHERE c.workspace_id=NEW.workspace_id AND c.attempt_id=NEW.attempt_id
   AND c.item_key=authority.repair_id::text AND c.budget_reference=authority.budget_reference AND c.admitted_at IS NOT NULL AND c.close_reason='' AND NOT c.cancel_requested)
  OR NOT EXISTS(SELECT 1 FROM workflow_jobs j WHERE j.workspace_id=attempt.workspace_id AND j.run_id=attempt.run_id AND j.id=attempt.job_id
   AND ((NEW.capability_code='image.generate' AND j.kind='keyframe') OR (NEW.capability_code='video.image_to_video' AND j.kind='video'))) THEN
  RAISE EXCEPTION 'AI_REPAIR_ATTEMPT_SCOPE_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_repair_execution_consumption_integrity BEFORE INSERT ON ai_repair_execution_consumptions FOR EACH ROW EXECUTE FUNCTION ai_repair_execution_consumption_guard();
CREATE TRIGGER ai_repair_execution_authority_immutable BEFORE UPDATE OR DELETE ON ai_repair_execution_authorities FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_repair_execution_authority_no_truncate BEFORE TRUNCATE ON ai_repair_execution_authorities FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_repair_execution_consumption_immutable BEFORE UPDATE OR DELETE ON ai_repair_execution_consumptions FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_repair_execution_consumption_no_truncate BEFORE TRUNCATE ON ai_repair_execution_consumptions FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();

CREATE OR REPLACE FUNCTION ai_execution_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE budget ai_execution_budgets;attempt ai_attempts;used_micros numeric;used_calls bigint;authority ai_repair_execution_authorities;stage jsonb;repair uuid;
BEGIN
 SELECT * INTO STRICT budget FROM ai_execution_budgets WHERE reference=NEW.budget_reference FOR UPDATE;
 SELECT * INTO STRICT attempt FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id;
 IF (attempt.provider,attempt.account_ref,attempt.region) IS DISTINCT FROM (budget.provider,budget.account_ref,budget.region) THEN RAISE EXCEPTION 'AI_EXECUTION_ACCOUNT_MISMATCH';END IF;
 SELECT budget.initial_micros+COALESCE(sum(micros),0),budget.initial_calls+count(*) INTO used_micros,used_calls FROM ai_execution_reservations WHERE budget_reference=budget.reference;
 IF used_micros+NEW.micros>budget.limit_micros THEN RAISE EXCEPTION 'AI_EXECUTION_BUDGET_EXHAUSTED';END IF;
 SELECT repair_id INTO repair FROM ai_repair_execution_consumptions WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id;
 IF repair IS NOT NULL THEN
  SELECT * INTO STRICT authority FROM ai_repair_execution_authorities WHERE workspace_id=NEW.workspace_id AND repair_id=repair;
  SELECT value INTO stage FROM jsonb_array_elements(authority.document->'Stages') WHERE value->'Selection'->>'CapabilityCode'=attempt.capability_code;
  IF authority.budget_reference<>NEW.budget_reference OR stage IS NULL OR (stage->>'MaxMicros')::bigint IS DISTINCT FROM NEW.micros THEN RAISE EXCEPTION 'AI_REPAIR_RESERVATION_SCOPE_MISMATCH';END IF;
 ELSE
  IF EXISTS(SELECT 1 FROM workflow_runs r WHERE r.workspace_id=attempt.workspace_id AND r.id=attempt.run_id AND r.funding_kind='platform_repair') THEN RAISE EXCEPTION 'AI_REPAIR_NATIVE_AUTHORITY_REQUIRED';END IF;
  IF used_calls>=GREATEST(budget.max_calls,COALESCE((SELECT max(max_calls) FROM ai_execution_budget_amendments WHERE budget_reference=budget.reference),budget.max_calls)) THEN RAISE EXCEPTION 'AI_EXECUTION_BUDGET_EXHAUSTED';END IF;
 END IF;
 RETURN NEW;
END $$;
