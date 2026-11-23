ALTER TABLE work_version_assessment_events ADD CONSTRAINT media_assessment_scoped_identity UNIQUE(workspace_id,id);
-- Covered repair preparation is distinct from a new paid creation intent.
CREATE TABLE ops_platform_repair_requests(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL REFERENCES workspaces(id),
 business_ref text NOT NULL CHECK(business_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 actor_id uuid NOT NULL REFERENCES admin_users(id),source_creator_id uuid NOT NULL REFERENCES merchant_users(id),
 source_work_version_id uuid NOT NULL,quality_event_id uuid NOT NULL,
 source_task_id uuid NOT NULL,source_request_id uuid NOT NULL,project_id uuid NOT NULL,
 source_file_id uuid NOT NULL,source_file_version_id uuid NOT NULL,
 source_sha256 text NOT NULL CHECK(source_sha256 ~ '^[a-f0-9]{64}$'),
 document_digest text NOT NULL CHECK(document_digest ~ '^[a-f0-9]{64}$'),
 scope_digest text NOT NULL CHECK(scope_digest ~ '^[a-f0-9]{64}$'),
 quality_policy text NOT NULL CHECK(quality_policy ~ '^[a-z][a-z0-9_.-]{0,63}$'),
 policy text NOT NULL CHECK(policy='m1-product-repair-v1'),created_at timestamptz NOT NULL,document jsonb NOT NULL,
 UNIQUE(workspace_id,id),UNIQUE(workspace_id,business_ref),
 FOREIGN KEY(workspace_id,source_work_version_id) REFERENCES work_versions(workspace_id,id),
 FOREIGN KEY(workspace_id,quality_event_id) REFERENCES work_version_assessment_events(workspace_id,id),
 FOREIGN KEY(workspace_id,source_task_id,source_request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 CHECK(COALESCE(document->>'id'=id::text AND document->>'actorId'=actor_id::text AND document->>'policy'=policy
  AND (document->>'createdAt')::timestamptz=created_at AND document->'input'->>'workspaceId'=workspace_id::text
  AND document->'input'->>'businessRef'=business_ref AND document->'input'->>'sourceWorkVersionId'=source_work_version_id::text
  AND document->'input'->>'qualityEventId'=quality_event_id::text AND document->'source'->>'projectId'=project_id::text
  AND document->'source'->>'taskId'=source_task_id::text AND document->'source'->>'requestId'=source_request_id::text
  AND document->'source'->>'creatorId'=source_creator_id::text AND document->'source'->>'fileId'=source_file_id::text
  AND document->'source'->>'fileVersionId'=source_file_version_id::text AND document->'source'->>'fileSHA256'=source_sha256
  AND document->'source'->>'documentDigest'=document_digest AND document->'source'->>'scopeDigest'=scope_digest
  AND document->'source'->>'qualityPolicy'=quality_policy AND jsonb_array_length(document->'source'->'stages')=2,false))
);
CREATE TABLE creation_task_repair_origins(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,project_id uuid NOT NULL,
 source_task_id uuid NOT NULL,source_request_id uuid NOT NULL,source_work_version_id uuid NOT NULL,
 quality_event_id uuid NOT NULL,scope_digest text NOT NULL CHECK(scope_digest ~ '^[a-f0-9]{64}$'),
 project_revision bigint NOT NULL CHECK(project_revision>=0),child_task_id uuid NOT NULL,child_request_id uuid NOT NULL,
 input_digest text NOT NULL CHECK(input_digest ~ '^[a-f0-9]{64}$'),created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,child_task_id),UNIQUE(workspace_id,child_request_id),UNIQUE(workspace_id,id),
 CHECK(source_task_id<>child_task_id AND source_request_id<>child_request_id),
 FOREIGN KEY(workspace_id,id) REFERENCES ops_platform_repair_requests(workspace_id,id),
 FOREIGN KEY(workspace_id,child_task_id,child_request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 FOREIGN KEY(workspace_id,source_task_id,source_request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id)
);
CREATE TABLE billing_platform_repair_stages(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,request_id uuid NOT NULL,
 source_task_id uuid NOT NULL,source_output_id uuid NOT NULL,original_action_id uuid NOT NULL,
 capability_code text NOT NULL CHECK(capability_code IN ('image.generate','video.image_to_video')),
 unit_id uuid NOT NULL,line_key text NOT NULL,logical_unit_id uuid NOT NULL,repair_scope_id uuid NOT NULL,
 quantity text NOT NULL,source_digest text NOT NULL CHECK(source_digest ~ '^[a-f0-9]{64}$'),
 UNIQUE(workspace_id,request_id,capability_code),
 FOREIGN KEY(workspace_id,request_id) REFERENCES ops_platform_repair_requests(workspace_id,id),
 FOREIGN KEY(workspace_id,source_output_id) REFERENCES creation_stage_outputs(workspace_id,id),
 FOREIGN KEY(workspace_id,unit_id,line_key,id) REFERENCES billing_settlement_actions(workspace_id,unit_id,line_key,id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(workspace_id,unit_id,line_key,original_action_id) REFERENCES billing_settlement_actions(workspace_id,unit_id,line_key,id)
);
CREATE TABLE ops_platform_repair_receipts(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,request_id uuid NOT NULL,
 child_task_id uuid NOT NULL,child_request_id uuid NOT NULL,input_digest text NOT NULL CHECK(input_digest ~ '^[a-f0-9]{64}$'),
 recorded_at timestamptz NOT NULL,document jsonb NOT NULL,
 UNIQUE(workspace_id,request_id),
 FOREIGN KEY(workspace_id,request_id) REFERENCES ops_platform_repair_requests(workspace_id,id),
 FOREIGN KEY(workspace_id,child_task_id,child_request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 CHECK(COALESCE(document->>'id'=id::text AND document->'request'->>'id'=request_id::text
  AND document->'request'->'input'->>'workspaceId'=workspace_id::text AND (document->>'recordedAt')::timestamptz=recorded_at
  AND document->'effect'->>'taskId'=child_task_id::text AND document->'effect'->>'requestId'=child_request_id::text
  AND document->'effect'->>'inputDigest'=input_digest AND jsonb_array_length(document->'effect'->'stages')=2,false))
);
CREATE FUNCTION ops_platform_repair_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item jsonb;
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM work_versions v JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
  JOIN creation_video_tasks t ON t.workspace_id=v.workspace_id AND t.id=v.video_task_id
  JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id
  JOIN workflow_dags g ON g.workspace_id=v.workspace_id AND g.id=v.graph_id
  JOIN workflow_storyboard_releases release ON release.workspace_id=g.workspace_id AND release.job_id=g.root_job_id
  JOIN work_version_assessment_events e ON e.workspace_id=v.workspace_id AND e.id=NEW.quality_event_id
  JOIN work_version_axis_heads q ON q.workspace_id=e.workspace_id AND q.work_version_id=e.work_version_id AND q.stream='quality' AND q.event_id=e.id
  JOIN work_version_axis_heads h ON h.workspace_id=v.workspace_id AND h.work_version_id=v.id AND h.stream='technical'
  JOIN work_version_assessment_events tech ON tech.workspace_id=h.workspace_id AND tech.id=h.event_id AND tech.state='succeeded'
  WHERE v.workspace_id=NEW.workspace_id AND v.id=NEW.source_work_version_id AND t.id=NEW.source_task_id
   AND r.id=NEW.source_request_id AND r.created_by=NEW.source_creator_id AND t.project_id=NEW.project_id
   AND t.status='succeeded' AND t.kind='single' AND r.workflow_type='marketing_video'
   AND g.root_job_id=t.execution_scope_id AND release.document_digest=NEW.document_digest
   AND e.work_version_id=v.id AND e.stream='quality' AND e.state='defect' AND e.reason_class='objective' AND e.reason_code='PRODUCT_MISMATCH'
   AND e.policy_ref=NEW.quality_policy AND e.actor_domain='admin' AND e.file_id=o.file_id AND e.file_version_id=o.file_version_id AND e.file_sha256=o.file_sha256
   AND o.file_id=NEW.source_file_id AND o.file_version_id=NEW.source_file_version_id AND o.file_sha256=NEW.source_sha256
   AND EXISTS(SELECT 1 FROM creation_task_final_outputs f WHERE f.workspace_id=v.workspace_id AND f.scope_id=t.execution_scope_id AND f.work_version_id=v.id AND f.cycle<=t.execution_cycle)
 ) THEN RAISE EXCEPTION 'PLATFORM_REPAIR_SOURCE_INVALID';END IF;
 IF NEW.document->'source'->'stages'->0->>'capabilityCode'<>'image.generate'
 OR NEW.document->'source'->'stages'->1->>'capabilityCode'<>'video.image_to_video' THEN RAISE EXCEPTION 'PLATFORM_REPAIR_STAGE_SET_INVALID';END IF;
 FOR item IN SELECT jsonb_array_elements(NEW.document->'source'->'stages') LOOP
  IF NOT EXISTS(
   SELECT 1 FROM creation_stage_outputs s JOIN creation_stage_publications p ON p.workspace_id=s.workspace_id AND p.output_id=s.id
   JOIN billing_settlement_actions a ON a.workspace_id=p.workspace_id AND a.id=p.result_id
   JOIN billing_marketing_budgets budget ON budget.workspace_id=s.workspace_id AND budget.video_task_id=s.task_id AND budget.base_unit_id=a.unit_id
   JOIN billing_units u ON u.workspace_id=a.workspace_id AND u.id=a.unit_id
   WHERE s.workspace_id=NEW.workspace_id AND s.task_id=NEW.source_task_id AND s.id::text=item->>'sourceOutputId'
   AND s.creator_id=NEW.source_creator_id AND p.result_id::text=item->>'originalActionId' AND a.kind='complete'
   AND a.unit_id::text=item->>'unitId' AND a.line_key=item->>'lineKey' AND a.document->'Fact'->>'OutputID'=s.id::text
   AND a.document->'Fact'->>'OutputDigest'=s.digest AND s.digest=item->>'outputDigest'
   AND a.document->'Fact'->>'LogicalUnitID'=item->>'logicalUnitId' AND a.document->'Fact'->>'RepairScopeID'=budget.id::text
   AND budget.id::text=item->>'repairScopeId' AND a.document->'Fact'->>'Quantity'=item->>'quantity'
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') l WHERE l->>'key'=a.line_key AND l->>'capabilityCode'=item->>'capabilityCode')
   AND ((s.kind='keyframe' AND item->>'capabilityCode'='image.generate') OR (s.kind='video' AND item->>'capabilityCode'='video.image_to_video'))
  ) THEN RAISE EXCEPTION 'PLATFORM_REPAIR_STAGE_SOURCE_INVALID';END IF;
 END LOOP;
 IF NOT EXISTS(SELECT 1 FROM ops_platform_repair_receipts c WHERE c.workspace_id=NEW.workspace_id AND c.request_id=NEW.id)
 OR (SELECT count(*) FROM billing_platform_repair_stages b WHERE b.workspace_id=NEW.workspace_id AND b.request_id=NEW.id)<>2
 THEN RAISE EXCEPTION 'PLATFORM_REPAIR_PREPARATION_INCOMPLETE';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ops_platform_repair_source AFTER INSERT ON ops_platform_repair_requests DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ops_platform_repair_source_guard();
CREATE FUNCTION creation_repair_origin_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM ops_platform_repair_requests a JOIN creation_video_tasks source ON source.workspace_id=a.workspace_id AND source.id=a.source_task_id
  JOIN creation_requests original ON original.workspace_id=source.workspace_id AND original.id=source.request_id
  JOIN creation_video_tasks child ON child.workspace_id=a.workspace_id AND child.id=NEW.child_task_id
  JOIN creation_requests replacement ON replacement.workspace_id=child.workspace_id AND replacement.id=child.request_id
  JOIN creation_request_bodies ob ON ob.workspace_id=original.workspace_id AND ob.request_id=original.id
  JOIN creation_request_bodies cb ON cb.workspace_id=replacement.workspace_id AND cb.request_id=replacement.id
  WHERE a.workspace_id=NEW.workspace_id AND a.id=NEW.id AND a.source_task_id=NEW.source_task_id AND a.source_request_id=NEW.source_request_id
   AND a.source_work_version_id=NEW.source_work_version_id AND a.quality_event_id=NEW.quality_event_id AND a.scope_digest=NEW.scope_digest
   AND child.request_id=NEW.child_request_id AND child.project_id=a.project_id AND child.project_id=NEW.project_id AND child.kind='single'
   AND replacement.created_by=original.created_by AND replacement.project_id=original.project_id AND replacement.draft_id=original.draft_id
   AND replacement.draft_revision=original.draft_revision AND replacement.skill_id=original.skill_id AND replacement.skill_version_id=original.skill_version_id
   AND replacement.workflow_type=original.workflow_type AND replacement.project_revision=NEW.project_revision
   AND replacement.business_key='platform-repair:'||a.id::text AND cb.body_ciphertext<>ob.body_ciphertext
   AND EXISTS(SELECT 1 FROM creation_task_events e WHERE e.workspace_id=child.workspace_id AND e.video_task_id=child.id AND e.kind='platform_repair_admitted' AND e.details->>'requestId'=a.id::text)
 ) THEN RAISE EXCEPTION 'CREATION_REPAIR_ORIGIN_INVALID';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_repair_origin_source AFTER INSERT ON creation_task_repair_origins DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_repair_origin_guard();
CREATE FUNCTION billing_platform_repair_stage_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM ops_platform_repair_requests r JOIN billing_settlement_actions original ON original.workspace_id=r.workspace_id AND original.id=NEW.original_action_id
  JOIN billing_settlement_actions auth_action ON auth_action.workspace_id=original.workspace_id AND auth_action.id=NEW.id
  WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.request_id AND r.source_task_id=NEW.source_task_id AND r.scope_digest=NEW.source_digest
   AND original.kind='complete' AND original.unit_id=NEW.unit_id AND original.line_key=NEW.line_key
   AND original.document->'Fact'->>'OutputID'=NEW.source_output_id::text AND original.document->'Fact'->>'LogicalUnitID'=NEW.logical_unit_id::text
   AND original.document->'Fact'->>'RepairScopeID'=NEW.repair_scope_id::text AND original.document->'Fact'->>'Quantity'=NEW.quantity
   AND auth_action.kind='repair' AND auth_action.unit_id=original.unit_id AND auth_action.line_key=original.line_key
   AND auth_action.charged=0 AND auth_action.released=0 AND auth_action.returned=0 AND auth_action.waived_credits=0
   AND auth_action.document->'Fact'->>'Reason'='objective_defect' AND auth_action.document->'Fact'->>'ProofID'=NEW.id::text
   AND auth_action.document->'Fact'->>'OriginalActionID'=original.id::text AND auth_action.document->'Fact'->>'RepairScopeID'=NEW.repair_scope_id::text
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(r.document->'source'->'stages') item WHERE item->>'capabilityCode'=NEW.capability_code AND item->>'sourceOutputId'=NEW.source_output_id::text AND item->>'originalActionId'=original.id::text AND item->>'unitId'=NEW.unit_id::text AND item->>'lineKey'=NEW.line_key AND item->>'logicalUnitId'=NEW.logical_unit_id::text AND item->>'repairScopeId'=NEW.repair_scope_id::text AND item->>'quantity'=NEW.quantity)
 ) THEN RAISE EXCEPTION 'BILLING_PLATFORM_REPAIR_AUTHORITY_INVALID';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_platform_repair_stage_source AFTER INSERT ON billing_platform_repair_stages DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_platform_repair_stage_guard();
CREATE FUNCTION ops_platform_repair_receipt_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item jsonb;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM ops_platform_repair_requests r JOIN creation_task_repair_origins c ON c.workspace_id=r.workspace_id AND c.id=r.id WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.request_id AND NEW.document->'request'=r.document AND c.child_task_id=NEW.child_task_id AND c.child_request_id=NEW.child_request_id AND c.input_digest=NEW.input_digest)
 THEN RAISE EXCEPTION 'PLATFORM_REPAIR_RECEIPT_INVALID';END IF;
 FOR item IN SELECT jsonb_array_elements(NEW.document->'effect'->'stages') LOOP
  IF NOT EXISTS(SELECT 1 FROM billing_platform_repair_stages b WHERE b.workspace_id=NEW.workspace_id AND b.request_id=NEW.request_id AND b.id::text=item->>'actionId' AND b.capability_code=item->>'capabilityCode' AND b.source_output_id::text=item->>'sourceOutputId' AND b.original_action_id::text=item->>'originalActionId' AND b.unit_id::text=item->>'unitId' AND b.line_key=item->>'lineKey' AND b.logical_unit_id::text=item->>'logicalUnitId' AND b.repair_scope_id::text=item->>'repairScopeId' AND b.quantity=item->>'quantity') THEN RAISE EXCEPTION 'PLATFORM_REPAIR_STAGE_RECEIPT_INVALID';END IF;
 END LOOP;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ops_platform_repair_receipt_source AFTER INSERT ON ops_platform_repair_receipts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ops_platform_repair_receipt_guard();
CREATE FUNCTION creation_repair_paid_intent_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM creation_task_repair_origins WHERE workspace_id=NEW.workspace_id AND child_task_id=NEW.video_task_id)
 THEN RAISE EXCEPTION 'REPAIR_REQUIRES_COVERED_EXECUTION' USING ERRCODE='23514';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_repair_no_paid_intent BEFORE INSERT ON creation_confirmations FOR EACH ROW EXECUTE FUNCTION creation_repair_paid_intent_guard();
CREATE TRIGGER ops_platform_repair_request_immutable BEFORE UPDATE OR DELETE ON ops_platform_repair_requests FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_platform_repair_request_no_truncate BEFORE TRUNCATE ON ops_platform_repair_requests FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_platform_repair_receipt_immutable BEFORE UPDATE OR DELETE ON ops_platform_repair_receipts FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_platform_repair_receipt_no_truncate BEFORE TRUNCATE ON ops_platform_repair_receipts FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER creation_task_repair_immutable BEFORE UPDATE OR DELETE ON creation_task_repair_origins FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER creation_task_repair_no_truncate BEFORE TRUNCATE ON creation_task_repair_origins FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER billing_platform_repair_immutable BEFORE UPDATE OR DELETE ON billing_platform_repair_stages FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_platform_repair_no_truncate BEFORE TRUNCATE ON billing_platform_repair_stages FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
