-- Only references/constraints are added to source domains; their facts stay put.
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_run_billing_identity UNIQUE(workspace_id,id,billing_unit_id);
ALTER TABLE platform_capabilities ADD CONSTRAINT capability_code_identity UNIQUE(id,code);
ALTER TABLE platform_model_tier_assignments ADD CONSTRAINT assignment_model_identity UNIQUE(tier_id,id,provider,model);
ALTER TABLE platform_routes ADD CONSTRAINT route_capability_identity UNIQUE(id,capability_id,tier_id);
ALTER TABLE platform_route_versions ADD CONSTRAINT route_execution_identity
 UNIQUE(route_id,id,state,tier_id,assignment_id,account_ref,region);

-- A preparation fact does not imply a provider submission or technical success.
-- Existing runs/jobs are deliberately not backfilled with invented calls.
CREATE TABLE ai_attempts (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 billing_unit_id uuid NOT NULL,
 attempt_number bigint NOT NULL CHECK(attempt_number>0),
 provider_request_key uuid NOT NULL UNIQUE,
 capability_id uuid NOT NULL,
 capability_version_id uuid NOT NULL,
 capability_code text NOT NULL,
 tier_id uuid NOT NULL,
 tier_version_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 assignment_version_id uuid NOT NULL,
 route_id uuid NOT NULL,
 route_version_id uuid NOT NULL,
 catalog_state text NOT NULL DEFAULT 'published' CHECK(catalog_state='published'),
 provider text NOT NULL,
 model text NOT NULL,
 account_ref text NOT NULL,
 region text NOT NULL,
 trace_id text NOT NULL CHECK(trace_id='' OR (trace_id ~ '^[0-9a-f]{32}$' AND trace_id<>repeat('0',32))),
 span_id text NOT NULL CHECK(span_id='' OR (span_id ~ '^[0-9a-f]{16}$' AND span_id<>repeat('0',16))),
 input_digest text NOT NULL CHECK(input_digest='' OR (input_digest ~ '^[0-9a-f]{64}$' AND input_digest<>repeat('0',64))),
 prepared_at timestamptz NOT NULL,
 CHECK((trace_id='')=(span_id='')),
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,job_id,attempt_number),
 UNIQUE(workspace_id,id,provider,account_ref,region),
 FOREIGN KEY(workspace_id,run_id,job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 FOREIGN KEY(workspace_id,run_id,billing_unit_id) REFERENCES workflow_runs(workspace_id,id,billing_unit_id),
 FOREIGN KEY(capability_id,capability_code) REFERENCES platform_capabilities(id,code),
 FOREIGN KEY(capability_id,capability_version_id,catalog_state) REFERENCES platform_capability_versions(capability_id,id,state),
 FOREIGN KEY(tier_id,tier_version_id,catalog_state) REFERENCES platform_capability_tier_versions(tier_id,id,state),
 FOREIGN KEY(tier_id,assignment_id,provider,model) REFERENCES platform_model_tier_assignments(tier_id,id,provider,model),
 FOREIGN KEY(assignment_id,assignment_version_id,catalog_state) REFERENCES platform_model_tier_assignment_versions(assignment_id,id,state),
 FOREIGN KEY(route_id,capability_id,tier_id) REFERENCES platform_routes(id,capability_id,tier_id),
 FOREIGN KEY(route_id,route_version_id,catalog_state,tier_id,assignment_id,account_ref,region)
 REFERENCES platform_route_versions(route_id,id,state,tier_id,assignment_id,account_ref,region)
);
CREATE INDEX ai_attempts_run ON ai_attempts(workspace_id,run_id,prepared_at,id);

-- Acceptance identifiers are appended separately so the preparation never changes.
CREATE TABLE ai_attempt_external_ids (
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 provider text NOT NULL,
 account_ref text NOT NULL,
 region text NOT NULL,
 external_id text NOT NULL CHECK(external_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$'),
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,attempt_id),
 UNIQUE(provider,account_ref,region,external_id),
 FOREIGN KEY(workspace_id,attempt_id,provider,account_ref,region)
 REFERENCES ai_attempts(workspace_id,id,provider,account_ref,region)
);
CREATE FUNCTION ai_preserve_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'AI_IDENTITY_IMMUTABLE';
END $$;
CREATE TRIGGER ai_attempt_identity BEFORE UPDATE OR DELETE ON ai_attempts FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_attempt_no_truncate BEFORE TRUNCATE ON ai_attempts FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_external_identity BEFORE UPDATE OR DELETE ON ai_attempt_external_ids FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_external_no_truncate BEFORE TRUNCATE ON ai_attempt_external_ids FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
