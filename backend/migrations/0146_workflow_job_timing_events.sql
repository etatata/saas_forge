-- Keep observations of actual scheduling and lease changes for as-of reports.
-- Jobs already present have no registration observation. Do not invent one.
CREATE TABLE workflow_job_timing_events (
 revision bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('registered','ready','scheduled','claimed','renewed','deferred','closed')),
 recorded_at timestamptz NOT NULL,
 fence bigint NOT NULL CHECK(fence>=0),
 ready_at timestamptz,
 lease_until timestamptz,
 FOREIGN KEY(workspace_id,run_id,job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 CHECK((kind IN ('claimed','renewed')) = (lease_until IS NOT NULL)),
 CHECK((kind IN ('ready','scheduled','deferred') AND ready_at IS NOT NULL)
  OR (kind IN ('claimed','renewed','closed') AND ready_at IS NULL)
  OR kind='registered'),
 CHECK(ready_at IS NULL OR ready_at>=recorded_at)
);
CREATE INDEX workflow_job_timing_job_revision ON workflow_job_timing_events(workspace_id,job_id,revision);
CREATE UNIQUE INDEX workflow_job_timing_registered ON workflow_job_timing_events(workspace_id,job_id) WHERE kind='registered';
CREATE TRIGGER workflow_job_timing_immutable BEFORE UPDATE OR DELETE ON workflow_job_timing_events
 FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_job_timing_no_truncate BEFORE TRUNCATE ON workflow_job_timing_events
 FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();

CREATE FUNCTION workflow_observe_job_timing() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 observed_at timestamptz := clock_timestamp();
 event_kind text;
 event_ready_at timestamptz;
 event_lease_until timestamptz;
BEGIN
 IF TG_OP='INSERT' THEN
  event_kind := 'registered';
  IF NEW.job_key NOT LIKE 'dag:%' THEN
   event_ready_at := greatest(observed_at,NEW.next_run_at);
  END IF;
 ELSIF NEW.status='running' AND NEW.fence<>OLD.fence THEN
  event_kind := 'claimed';
  event_lease_until := NEW.lease_until;
 ELSIF NEW.status='running' AND NEW.lease_until IS DISTINCT FROM OLD.lease_until THEN
  event_kind := 'renewed';
  event_lease_until := NEW.lease_until;
 ELSIF NEW.status='queued' AND OLD.status='running' THEN
  event_kind := 'deferred';
  event_ready_at := greatest(observed_at,NEW.next_run_at);
 ELSIF NEW.status='queued' AND NEW.next_run_at IS DISTINCT FROM OLD.next_run_at THEN
  event_kind := 'scheduled';
  event_ready_at := greatest(observed_at,NEW.next_run_at);
 ELSIF NEW.status<>OLD.status THEN
  event_kind := 'closed';
 ELSE
  RETURN NEW;
 END IF;
 INSERT INTO workflow_job_timing_events(workspace_id,run_id,job_id,kind,recorded_at,fence,ready_at,lease_until)
 VALUES(NEW.workspace_id,NEW.run_id,NEW.id,event_kind,observed_at,NEW.fence,event_ready_at,event_lease_until);
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_timing_registration AFTER INSERT ON workflow_jobs
 FOR EACH ROW EXECUTE FUNCTION workflow_observe_job_timing();
CREATE TRIGGER workflow_job_timing_transition AFTER UPDATE OF status,next_run_at,fence,lease_until ON workflow_jobs
 FOR EACH ROW WHEN(OLD.status IS DISTINCT FROM NEW.status OR OLD.next_run_at IS DISTINCT FROM NEW.next_run_at
  OR OLD.fence IS DISTINCT FROM NEW.fence OR OLD.lease_until IS DISTINCT FROM NEW.lease_until)
 EXECUTE FUNCTION workflow_observe_job_timing();

CREATE FUNCTION workflow_observe_dag_readiness() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE observed_at timestamptz := clock_timestamp();
BEGIN
 INSERT INTO workflow_job_timing_events(workspace_id,run_id,job_id,kind,recorded_at,fence,ready_at)
 SELECT j.workspace_id,j.run_id,j.id,'ready',observed_at,j.fence,greatest(observed_at,j.next_run_at)
 FROM workflow_jobs j WHERE j.workspace_id=NEW.workspace_id AND j.run_id=NEW.run_id AND j.id=NEW.job_id AND j.status='queued';
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_job_timing_dag_initial_ready AFTER INSERT ON workflow_dag_cycle_nodes
 FOR EACH ROW WHEN(NEW.state='ready' AND NEW.reused_result_id IS NULL)
 EXECUTE FUNCTION workflow_observe_dag_readiness();
CREATE TRIGGER workflow_job_timing_dag_ready AFTER UPDATE OF state ON workflow_dag_cycle_nodes
 FOR EACH ROW WHEN(NEW.state='ready' AND OLD.state='blocked' AND NEW.reused_result_id IS NULL)
 EXECUTE FUNCTION workflow_observe_dag_readiness();

-- The exact run/attempt lookup already uses ai_attempts_run from 0060.
DROP INDEX ai_attempts_task_report_runs;
