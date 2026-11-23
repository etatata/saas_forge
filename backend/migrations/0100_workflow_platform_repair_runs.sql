-- Quote identity remains strict. Covered runs retain the original paid unit /
-- confirmation, and establish their own task through the repair origin.
ALTER TABLE workflow_runs ADD COLUMN funding_kind text NOT NULL DEFAULT 'quote' CHECK(funding_kind IN ('quote','platform_repair')),
 ADD COLUMN repair_id uuid,
 ADD COLUMN normal_task_id uuid GENERATED ALWAYS AS (CASE WHEN funding_kind='quote' THEN video_task_id END) STORED,
 ADD CONSTRAINT workflow_run_funding_shape CHECK((funding_kind='quote' AND repair_id IS NULL) OR (funding_kind='platform_repair' AND repair_id IS NOT NULL AND stage='repair')),
 ADD CONSTRAINT workflow_run_repair_origin FOREIGN KEY(workspace_id,repair_id) REFERENCES creation_task_repair_origins(workspace_id,id);
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='workflow_runs'::regclass AND confrelid='creation_confirmations'::regclass LOOP
  EXECUTE format('ALTER TABLE workflow_runs DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_quote_confirmation_task_fk FOREIGN KEY(workspace_id,confirmation_id,project_id,normal_task_id,stage,project_revision)
 REFERENCES creation_confirmations(workspace_id,id,project_id,video_task_id,stage,project_revision);
ALTER TABLE workflow_runs DROP CONSTRAINT workflow_runs_workspace_id_confirmation_id_cycle_key,
 DROP CONSTRAINT workflow_runs_workspace_id_billing_unit_id_key;
CREATE UNIQUE INDEX workflow_quote_confirmation_once ON workflow_runs(workspace_id,confirmation_id,cycle) WHERE funding_kind='quote';
CREATE UNIQUE INDEX workflow_quote_unit_once ON workflow_runs(workspace_id,billing_unit_id) WHERE funding_kind='quote';
CREATE UNIQUE INDEX workflow_repair_run_once ON workflow_runs(workspace_id,repair_id) WHERE funding_kind='platform_repair';
CREATE TABLE workflow_platform_repair_commands(
 workspace_id uuid NOT NULL,repair_id uuid NOT NULL,run_id uuid NOT NULL,root_job_id uuid NOT NULL,
 source_run_id uuid NOT NULL,source_root_job_id uuid NOT NULL,
 source_document_digest text NOT NULL CHECK(source_document_digest ~ '^[a-f0-9]{64}$'),
 compiler_rule text NOT NULL CHECK(compiler_rule='shot-compiler-v1'),command_digest text NOT NULL CHECK(command_digest ~ '^[a-f0-9]{64}$'),snapshot jsonb NOT NULL,document jsonb NOT NULL,
 PRIMARY KEY(workspace_id,repair_id),UNIQUE(workspace_id,run_id),UNIQUE(workspace_id,root_job_id),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES creation_task_repair_origins(workspace_id,id),
 FOREIGN KEY(workspace_id,run_id,root_job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 FOREIGN KEY(workspace_id,source_run_id,source_root_job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 CHECK(run_id<>source_run_id AND root_job_id<>source_root_job_id),
 CHECK(COALESCE(document->>'ID'=repair_id::text AND document->>'SourceRunID'=source_run_id::text
  AND document->>'SourceRootJobID'=source_root_job_id::text AND document->>'SourceDocumentDigest'=source_document_digest
  AND document->>'CompilerRule'=compiler_rule AND document->>'Digest'=command_digest AND document->'Snapshot'=snapshot
  AND document->'Run'->>'ID'=run_id::text AND document->'Run'->>'JobID'=root_job_id::text
  AND document->'Run'->>'WorkspaceID'=workspace_id::text,false))
);
CREATE FUNCTION workflow_platform_repair_command_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM workflow_runs child JOIN creation_task_repair_origins origin ON origin.workspace_id=child.workspace_id AND origin.id=child.repair_id
  JOIN ops_platform_repair_requests request ON request.workspace_id=origin.workspace_id AND request.id=origin.id
  JOIN ops_platform_repair_receipts receipt ON receipt.workspace_id=origin.workspace_id AND receipt.request_id=origin.id
  JOIN workflow_runs original ON original.workspace_id=origin.workspace_id AND original.id=NEW.source_run_id
  JOIN workflow_storyboard_releases production ON production.workspace_id=original.workspace_id AND production.run_id=original.id AND production.job_id=NEW.source_root_job_id
  JOIN work_versions version ON version.workspace_id=request.workspace_id AND version.id=request.source_work_version_id
  JOIN workflow_jobs root ON root.workspace_id=child.workspace_id AND root.run_id=child.id AND root.id=NEW.root_job_id
  WHERE child.workspace_id=NEW.workspace_id AND child.id=NEW.run_id AND child.repair_id=NEW.repair_id AND child.funding_kind='platform_repair'
   AND child.video_task_id=origin.child_task_id AND child.request_id=origin.child_request_id AND child.project_id=origin.project_id
   AND child.project_revision=origin.project_revision AND child.video_task_id=receipt.child_task_id AND child.request_id=receipt.child_request_id
   AND original.video_task_id=origin.source_task_id AND original.request_id=origin.source_request_id AND original.project_id=child.project_id
   AND original.funding_kind='quote' AND original.billing_unit_id=child.billing_unit_id AND original.confirmation_id=child.confirmation_id
   AND version.run_id=original.id AND version.video_task_id=original.video_task_id
   AND production.snapshot=NEW.snapshot AND production.document_digest=NEW.source_document_digest AND production.document_digest=request.document_digest
   AND root.kind='stage_start' AND root.job_key='stage_start'
   AND NEW.document->'Run'->>'ProjectID'=child.project_id::text AND NEW.document->'Run'->>'VideoTaskID'=child.video_task_id::text
   AND NEW.document->'Run'->>'RequestID'=child.request_id::text AND NEW.document->'Run'->>'ConfirmationID'=child.confirmation_id::text
   AND NEW.document->'Run'->>'UnitID'=child.billing_unit_id::text AND NEW.document->'Run'->>'WorkflowType'=child.workflow_type
   AND NEW.document->'Run'->>'Stage'=child.stage AND (NEW.document->'Run'->>'ProjectRevision')::bigint=child.project_revision
   AND (NEW.document->'Run'->>'CreatedAt')::timestamptz=child.created_at
   AND (SELECT count(*) FROM billing_platform_repair_stages stage WHERE stage.workspace_id=origin.workspace_id AND stage.request_id=origin.id AND stage.unit_id=child.billing_unit_id)=2
 ) THEN RAISE EXCEPTION 'WORKFLOW_REPAIR_COMMAND_SOURCE_MISMATCH';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_platform_repair_command_integrity AFTER INSERT ON workflow_platform_repair_commands
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_platform_repair_command_guard();
CREATE FUNCTION workflow_platform_repair_run_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.funding_kind='platform_repair' AND NOT EXISTS(SELECT 1 FROM workflow_platform_repair_commands c WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.id AND c.repair_id=NEW.repair_id) THEN
  RAISE EXCEPTION 'WORKFLOW_REPAIR_RUN_INCOMPLETE';
 END IF;
 IF NEW.funding_kind='quote' AND EXISTS(SELECT 1 FROM creation_task_repair_origins o WHERE o.workspace_id=NEW.workspace_id AND o.child_task_id=NEW.video_task_id) THEN
  RAISE EXCEPTION 'WORKFLOW_REPAIR_CANNOT_USE_QUOTE';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_platform_repair_run_integrity AFTER INSERT ON workflow_runs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_platform_repair_run_guard();
CREATE FUNCTION workflow_platform_repair_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'WORKFLOW_REPAIR_IMMUTABLE';END $$;
CREATE TRIGGER workflow_platform_repair_command_immutable BEFORE UPDATE OR DELETE ON workflow_platform_repair_commands FOR EACH ROW EXECUTE FUNCTION workflow_platform_repair_immutable();
CREATE TRIGGER workflow_platform_repair_command_no_truncate BEFORE TRUNCATE ON workflow_platform_repair_commands FOR EACH STATEMENT EXECUTE FUNCTION workflow_platform_repair_immutable();
-- A covered run records a production outcome under its own origin command; it
-- cannot fabricate a merchant's second confirmation / stage_queued receipt.
CREATE OR REPLACE FUNCTION creation_require_run_queued_outcome() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.funding_kind='quote' THEN
  IF NOT EXISTS(SELECT 1 FROM creation_task_events WHERE workspace_id=NEW.workspace_id AND run_id=NEW.id AND kind='stage_queued') THEN
   RAISE EXCEPTION 'CREATION_QUEUED_OUTCOME_REQUIRED';
  END IF;
 ELSE
  IF NOT EXISTS(SELECT 1 FROM creation_task_execution_scopes s JOIN creation_task_outcome_events e ON e.workspace_id=s.workspace_id AND e.scope_id=s.root_job_id AND e.video_task_id=s.video_task_id
   JOIN workflow_platform_repair_commands c ON c.workspace_id=s.workspace_id AND c.run_id=s.run_id AND c.root_job_id=s.root_job_id AND c.repair_id=s.command_id
   WHERE s.workspace_id=NEW.workspace_id AND s.run_id=NEW.id AND s.video_task_id=NEW.video_task_id AND s.request_id=NEW.request_id AND s.project_id=NEW.project_id
    AND s.phase='production' AND s.command_kind='stage_start' AND e.status='queued' AND e.cycle=0) THEN
   RAISE EXCEPTION 'CREATION_REPAIR_QUEUED_OUTCOME_REQUIRED';
  END IF;
 END IF;
 RETURN NULL;
END $$;
-- Stored generated columns are recomputed after BEFORE triggers. Excluding
-- this derived value preserves ordinary status changes; its source identity
-- columns (funding_kind/video_task_id) remain immutable in the same guard.
DROP TRIGGER workflow_run_identity ON workflow_runs;
CREATE TRIGGER workflow_run_identity BEFORE UPDATE OR DELETE ON workflow_runs FOR EACH ROW
 EXECUTE FUNCTION workflow_preserve_execution_identity('{status,normal_task_id}');
