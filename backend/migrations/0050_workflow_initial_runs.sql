-- Only actual accepted task/confirmation facts can establish an initial run.
ALTER TABLE creation_confirmations ADD CONSTRAINT creation_execution_identity
 UNIQUE(workspace_id,id,project_id,video_task_id,stage,project_revision);
ALTER TABLE creation_requests ADD CONSTRAINT creation_request_workflow_identity UNIQUE(workspace_id,id,workflow_type);
ALTER TABLE creation_video_tasks ADD CONSTRAINT creation_task_request_identity UNIQUE(workspace_id,id,request_id);
ALTER TABLE billing_units ADD COLUMN confirmation_id uuid
 GENERATED ALWAYS AS (NULLIF(quote_snapshot->>'confirmationId','')::uuid) STORED;
ALTER TABLE billing_units ADD CONSTRAINT billing_unit_confirmation_identity
 UNIQUE(workspace_id,id,confirmation_id,quote_status);
CREATE TABLE workflow_runs (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 request_id uuid NOT NULL,
 confirmation_id uuid NOT NULL,
 billing_unit_id uuid NOT NULL,
 quote_status text NOT NULL DEFAULT 'confirmed' CHECK(quote_status='confirmed'),
 workflow_type text NOT NULL CHECK(workflow_type ~ '^[a-z][a-z0-9_]{0,63}$'),
 stage text NOT NULL,
 project_revision bigint NOT NULL CHECK(project_revision>=0),
 cycle bigint NOT NULL DEFAULT 1 CHECK(cycle=1),
 schema_version integer NOT NULL DEFAULT 1 CHECK(schema_version=1),
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','succeeded','failed','canceled')),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,confirmation_id,cycle),
 UNIQUE(workspace_id,billing_unit_id),
 FOREIGN KEY(workspace_id,confirmation_id,project_id,video_task_id,stage,project_revision)
 REFERENCES creation_confirmations(workspace_id,id,project_id,video_task_id,stage,project_revision),
 FOREIGN KEY(workspace_id,video_task_id,request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 FOREIGN KEY(workspace_id,request_id,workflow_type) REFERENCES creation_requests(workspace_id,id,workflow_type),
 FOREIGN KEY(workspace_id,billing_unit_id,confirmation_id,quote_status) REFERENCES billing_units(workspace_id,id,confirmation_id,quote_status)
);
CREATE TABLE workflow_jobs (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_key text NOT NULL CHECK(job_key='stage_start'),
 kind text NOT NULL CHECK(kind='stage_start'),
 schema_version integer NOT NULL DEFAULT 1 CHECK(schema_version=1),
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','succeeded','failed','canceled')),
 created_at timestamptz NOT NULL,
 next_run_at timestamptz NOT NULL,
 UNIQUE(workspace_id,run_id,id),
 UNIQUE(workspace_id,run_id,job_key),
 FOREIGN KEY(workspace_id,run_id) REFERENCES workflow_runs(workspace_id,id)
);
CREATE INDEX workflow_jobs_ready ON workflow_jobs(next_run_at,id) WHERE status='queued';
CREATE TABLE workflow_outbox (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind='run_ready'),
 schema_version integer NOT NULL DEFAULT 1 CHECK(schema_version=1),
 occurred_at timestamptz NOT NULL,
 processed_at timestamptz,
 UNIQUE(workspace_id,run_id,kind),
 FOREIGN KEY(workspace_id,run_id,job_id) REFERENCES workflow_jobs(workspace_id,run_id,id)
);
CREATE INDEX workflow_outbox_pending ON workflow_outbox(occurred_at,id) WHERE processed_at IS NULL;
CREATE FUNCTION workflow_initial_run_complete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_jobs j JOIN workflow_outbox o ON o.workspace_id=j.workspace_id AND o.run_id=j.run_id AND o.job_id=j.id WHERE j.workspace_id=NEW.workspace_id AND j.run_id=NEW.id AND j.job_key='stage_start' AND o.kind='run_ready') THEN
  RAISE EXCEPTION 'WORKFLOW_INITIAL_RUN_INCOMPLETE';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_initial_run_complete AFTER INSERT ON workflow_runs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_initial_run_complete();
CREATE FUNCTION workflow_preserve_execution_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'WORKFLOW_EXECUTION_FACT_IMMUTABLE'; END IF;
 IF (to_jsonb(OLD)-TG_ARGV[0]::text[]) IS DISTINCT FROM (to_jsonb(NEW)-TG_ARGV[0]::text[]) THEN
  RAISE EXCEPTION 'WORKFLOW_EXECUTION_FACT_IMMUTABLE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_run_identity BEFORE UPDATE OR DELETE ON workflow_runs FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{status}');
CREATE TRIGGER workflow_job_identity BEFORE UPDATE OR DELETE ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{status,next_run_at}');
CREATE TRIGGER workflow_outbox_identity BEFORE UPDATE OR DELETE ON workflow_outbox FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{processed_at}');
