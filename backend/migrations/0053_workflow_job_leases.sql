ALTER TABLE workflow_jobs
 ADD COLUMN lease_owner uuid,
 ADD COLUMN lease_until timestamptz,
 ADD COLUMN fence bigint NOT NULL DEFAULT 0 CHECK(fence>=0),
 ADD CONSTRAINT workflow_job_lease_shape CHECK(
  (status='running' AND lease_owner IS NOT NULL AND lease_until IS NOT NULL AND fence>0)
  OR (status<>'running' AND lease_owner IS NULL AND lease_until IS NULL)),
 ADD CONSTRAINT workflow_job_fenced_identity UNIQUE(workspace_id,run_id,id,fence);
-- Existing unleased running rows fail validation; do not invent an owner or
-- reset an execution whose external history has not been reconciled.
DROP TRIGGER workflow_job_identity ON workflow_jobs;
CREATE TRIGGER workflow_job_identity BEFORE UPDATE OR DELETE ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{status,next_run_at,lease_owner,lease_until,fence}');
CREATE INDEX workflow_jobs_expired_lease ON workflow_jobs(lease_until,id) WHERE status='running';
CREATE FUNCTION workflow_require_initial_job() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.status<>'queued' OR NEW.fence<>0 OR NEW.lease_owner IS NOT NULL OR NEW.lease_until IS NOT NULL THEN
  RAISE EXCEPTION 'WORKFLOW_JOB_INITIAL_STATE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_initial_state BEFORE INSERT ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_require_initial_job();
CREATE FUNCTION workflow_preserve_lease() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.fence<OLD.fence THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF NEW.fence-OLD.fence>1 THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF NEW.fence>OLD.fence THEN
  IF NEW.status<>'running' OR NEW.lease_until<=clock_timestamp()
   OR NOT (OLD.status='queued' OR (OLD.status='running' AND OLD.lease_until<=clock_timestamp())) THEN
   RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
  END IF;
 ELSIF OLD.status='running' THEN
  IF OLD.lease_until<=clock_timestamp() THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
  IF NEW.status='running' AND (NEW.lease_owner IS DISTINCT FROM OLD.lease_owner OR NEW.lease_until<OLD.lease_until) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 ELSIF NEW.status='running' OR NEW.status IN ('succeeded','failed') AND NEW.status IS DISTINCT FROM OLD.status THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 IF OLD.status IN ('succeeded','failed','canceled') AND NEW.status IS DISTINCT FROM OLD.status THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_lease BEFORE UPDATE ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_preserve_lease();
CREATE FUNCTION workflow_require_live_lease_commit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE job workflow_jobs%ROWTYPE;
BEGIN
 SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=NEW.id;
 IF NOT FOUND OR (job.status='running' AND job.lease_until<=clock_timestamp()) THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_z_active_lease_commit AFTER UPDATE ON workflow_jobs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.status='running') EXECUTE FUNCTION workflow_require_live_lease_commit();
CREATE TABLE workflow_job_results (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 owner_id uuid NOT NULL,
 fence bigint NOT NULL CHECK(fence>0),
 status text NOT NULL CHECK(status IN ('succeeded','failed')),
 created_at timestamptz NOT NULL,
 lease_until timestamptz NOT NULL CHECK(lease_until>created_at),
 UNIQUE(workspace_id,job_id),
 UNIQUE(workspace_id,run_id,job_id,fence,id),
 FOREIGN KEY(workspace_id,run_id,job_id,fence) REFERENCES workflow_jobs(workspace_id,run_id,id,fence)
);
CREATE FUNCTION workflow_require_result_lease() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE job workflow_jobs%ROWTYPE;
BEGIN
 SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=NEW.job_id FOR UPDATE;
 IF NOT FOUND OR job.run_id<>NEW.run_id OR job.status<>'running' OR job.fence<>NEW.fence OR job.lease_owner IS DISTINCT FROM NEW.owner_id OR job.lease_until IS DISTINCT FROM NEW.lease_until OR job.lease_until<=clock_timestamp() THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_result_live_lease BEFORE INSERT ON workflow_job_results FOR EACH ROW EXECUTE FUNCTION workflow_require_result_lease();
CREATE FUNCTION workflow_immutable_fact() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'WORKFLOW_EXECUTION_FACT_IMMUTABLE'; END $$;
CREATE TRIGGER workflow_job_result_immutable BEFORE UPDATE OR DELETE ON workflow_job_results FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_job_result_no_truncate BEFORE TRUNCATE ON workflow_job_results FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_outbox_no_truncate BEFORE TRUNCATE ON workflow_outbox FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();
ALTER TABLE workflow_outbox DROP CONSTRAINT workflow_outbox_kind_check,
 DROP CONSTRAINT workflow_outbox_workspace_id_run_id_kind_key,
 ADD COLUMN job_fence bigint,
 ADD COLUMN job_result_id uuid,
 ADD CONSTRAINT workflow_outbox_kind_check CHECK(kind IN ('run_ready','job_result')),
 ADD CONSTRAINT workflow_outbox_result_shape CHECK(
  (kind='run_ready' AND job_fence IS NULL AND job_result_id IS NULL)
  OR (kind='job_result' AND job_fence IS NOT NULL AND job_result_id IS NOT NULL)),
 ADD CONSTRAINT workflow_outbox_result_fk FOREIGN KEY(workspace_id,run_id,job_id,job_fence,job_result_id)
 REFERENCES workflow_job_results(workspace_id,run_id,job_id,fence,id);
CREATE UNIQUE INDEX workflow_outbox_run_ready_once ON workflow_outbox(workspace_id,run_id) WHERE kind='run_ready';
CREATE UNIQUE INDEX workflow_outbox_job_result_once ON workflow_outbox(workspace_id,job_result_id) WHERE kind='job_result';
CREATE FUNCTION workflow_result_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE result workflow_job_results%ROWTYPE;
BEGIN
 IF TG_TABLE_NAME='workflow_job_results' THEN
  result:=NEW;
 ELSE
  SELECT * INTO result FROM workflow_job_results WHERE workspace_id=NEW.workspace_id AND job_id=NEW.id;
  IF NOT FOUND THEN RAISE EXCEPTION 'WORKFLOW_JOB_RESULT_INCOMPLETE'; END IF;
 END IF;
 IF NOT EXISTS(SELECT 1 FROM workflow_jobs WHERE workspace_id=result.workspace_id AND id=result.job_id AND run_id=result.run_id AND fence=result.fence AND status=result.status AND lease_owner IS NULL AND lease_until IS NULL)
 OR NOT EXISTS(SELECT 1 FROM workflow_outbox WHERE workspace_id=result.workspace_id AND job_result_id=result.id AND kind='job_result') THEN
  RAISE EXCEPTION 'WORKFLOW_JOB_RESULT_INCOMPLETE';
 END IF;
 IF result.lease_until<=clock_timestamp() THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_result_complete AFTER INSERT ON workflow_job_results DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_result_complete();
CREATE CONSTRAINT TRIGGER workflow_finished_job_complete AFTER UPDATE ON workflow_jobs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.status IN ('succeeded','failed') AND NEW.fence>0 AND OLD.status IS DISTINCT FROM NEW.status) EXECUTE FUNCTION workflow_result_complete();
