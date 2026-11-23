-- A wait is not a job result. Its historical fence must survive the next claim.
CREATE TABLE workflow_job_deferrals (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL, run_id uuid NOT NULL, job_id uuid NOT NULL,
 owner_id uuid NOT NULL, fence bigint NOT NULL CHECK(fence>0 AND fence<9223372036854775807),
 reason text NOT NULL CHECK(reason IN ('account_wait','external_wait','reconciling')),
 requested_run_at timestamptz NOT NULL, next_run_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL, lease_until timestamptz NOT NULL CHECK(lease_until>created_at),
 UNIQUE(workspace_id,job_id,fence),
 FOREIGN KEY(workspace_id,run_id,job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 CHECK(next_run_at=GREATEST(requested_run_at,created_at) AND next_run_at<=created_at+interval '24 hours')
);
CREATE INDEX workflow_job_deferrals_recent ON workflow_job_deferrals(workspace_id,job_id,fence DESC);
CREATE TRIGGER workflow_job_deferral_immutable BEFORE UPDATE OR DELETE ON workflow_job_deferrals FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_job_deferral_no_truncate BEFORE TRUNCATE ON workflow_job_deferrals FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();

CREATE FUNCTION workflow_require_deferral_lease() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE j workflow_jobs; r workflow_runs;
BEGIN
 SELECT * INTO STRICT j FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=NEW.job_id FOR UPDATE;
 SELECT * INTO STRICT r FROM workflow_runs WHERE workspace_id=j.workspace_id AND id=j.run_id;
 IF j.run_id<>NEW.run_id OR j.status<>'running' OR j.fence<>NEW.fence OR j.lease_owner IS DISTINCT FROM NEW.owner_id OR j.lease_until IS DISTINCT FROM NEW.lease_until OR j.lease_until<=clock_timestamp() OR NEW.created_at>clock_timestamp() OR NEW.created_at<j.created_at OR r.status NOT IN ('queued','running') OR NOT workflow_dag_job_eligible(j.workspace_id,j.id) OR EXISTS(SELECT 1 FROM workflow_job_results WHERE workspace_id=j.workspace_id AND job_id=j.id) THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_deferral_lease BEFORE INSERT ON workflow_job_deferrals FOR EACH ROW EXECUTE FUNCTION workflow_require_deferral_lease();

CREATE FUNCTION workflow_require_recorded_deferral() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.status='running' AND NEW.status='queued' THEN
  IF OLD.lease_until<=clock_timestamp() OR NEW.fence<>OLD.fence OR NEW.lease_owner IS NOT NULL OR NEW.lease_until IS NOT NULL OR NOT EXISTS(
   SELECT 1 FROM workflow_job_deferrals d WHERE d.workspace_id=OLD.workspace_id AND d.run_id=OLD.run_id AND d.job_id=OLD.id AND d.owner_id=OLD.lease_owner AND d.fence=OLD.fence AND d.lease_until=OLD.lease_until AND d.next_run_at=NEW.next_run_at
  ) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 ELSIF OLD.fence>0 AND NEW.next_run_at IS DISTINCT FROM OLD.next_run_at THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_recorded_deferral BEFORE UPDATE ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_require_recorded_deferral();

CREATE FUNCTION workflow_deferral_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE d workflow_job_deferrals;
BEGIN
 IF TG_TABLE_NAME='workflow_job_deferrals' THEN d:=NEW;
 ELSE
  SELECT * INTO STRICT d FROM workflow_job_deferrals WHERE workspace_id=NEW.workspace_id AND job_id=NEW.id AND fence=NEW.fence;
 END IF;
 IF d.lease_until<=clock_timestamp() OR NOT EXISTS(
  SELECT 1 FROM workflow_jobs j WHERE j.workspace_id=d.workspace_id AND j.run_id=d.run_id AND j.id=d.job_id AND j.fence=d.fence AND j.status='queued' AND j.next_run_at=d.next_run_at AND j.lease_owner IS NULL AND j.lease_until IS NULL
 ) OR EXISTS(SELECT 1 FROM workflow_job_results WHERE workspace_id=d.workspace_id AND job_id=d.job_id) THEN
  RAISE EXCEPTION 'WORKFLOW_LEASE_LOST';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_job_deferral_complete AFTER INSERT ON workflow_job_deferrals DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_deferral_complete();
CREATE CONSTRAINT TRIGGER workflow_deferred_job_complete AFTER UPDATE ON workflow_jobs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(OLD.status='running' AND NEW.status='queued') EXECUTE FUNCTION workflow_deferral_complete();
