-- A bound output is not an assessment. Existing versions remain unassessed;
-- there is no inference/backfill from ready bytes or successful jobs.
ALTER TABLE work_version_outputs ADD CONSTRAINT media_assessment_file_identity
 UNIQUE(workspace_id,work_version_id,file_id,file_version_id,file_sha256);
ALTER TABLE work_versions ADD CONSTRAINT media_assessment_spec_identity
 UNIQUE(workspace_id,id,spec_digest);
ALTER TABLE workflow_job_results ADD CONSTRAINT workflow_result_workspace_identity
 UNIQUE(workspace_id,id);

CREATE TABLE work_version_assessment_events (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, work_version_id uuid NOT NULL,
 stream text NOT NULL CHECK(stream IN ('technical','machine_review','manual_review','quality','acceptance')),
 revision bigint NOT NULL CHECK(revision>0), action_id uuid NOT NULL,
 state text NOT NULL, reason_code text NOT NULL CHECK(reason_code ~ '^[A-Z][A-Z0-9_]{0,63}$'),
 reason_class text NOT NULL CHECK(reason_class IN ('technical','policy','unavailable','objective','subjective','confirmed')),
 actor_domain text NOT NULL CHECK(actor_domain IN ('system','admin','merchant')),
 admin_actor_id uuid REFERENCES admin_users(id), merchant_actor_id uuid REFERENCES merchant_users(id),
 producer_ref text CHECK(producer_ref ~ '^[a-z][a-z0-9_.-]{0,63}$'),
 actor_key text GENERATED ALWAYS AS (COALESCE(admin_actor_id::text,merchant_actor_id::text,producer_ref)) STORED NOT NULL,
 file_id uuid NOT NULL, file_version_id uuid NOT NULL, file_sha256 text NOT NULL CHECK(file_sha256 ~ '^[0-9a-f]{64}$'),
 spec_digest text NOT NULL CHECK(spec_digest ~ '^[0-9a-f]{64}$'),
 evidence_id uuid NOT NULL, evidence_digest text NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 policy_ref text NOT NULL CHECK(policy_ref ~ '^[a-z][a-z0-9_.-]{0,63}$'),
 technical_result_id uuid,
 occurred_at timestamptz NOT NULL, recorded_at timestamptz NOT NULL CHECK(recorded_at>=occurred_at),
 CHECK((stream='technical' AND state IN ('succeeded','failed'))
  OR (stream='machine_review' AND state IN ('pending','passed','rejected','unavailable'))
  OR (stream='manual_review' AND state IN ('passed','rejected'))
  OR (stream='quality' AND state IN ('passed','defect'))
  OR (stream='acceptance' AND state IN ('accepted','needs_repair','declined'))),
 CHECK((stream IN ('technical','machine_review') AND actor_domain='system' AND admin_actor_id IS NULL AND merchant_actor_id IS NULL AND producer_ref IS NOT NULL)
  OR (stream IN ('manual_review','quality') AND actor_domain='admin' AND admin_actor_id IS NOT NULL AND merchant_actor_id IS NULL AND producer_ref IS NULL)
  OR (stream='acceptance' AND actor_domain='merchant' AND merchant_actor_id IS NOT NULL AND admin_actor_id IS NULL AND producer_ref IS NULL)),
 CHECK((stream='technical')=(technical_result_id IS NOT NULL)),
 UNIQUE(workspace_id,actor_domain,actor_key,action_id),
 UNIQUE(workspace_id,work_version_id,stream,revision),
 UNIQUE(workspace_id,work_version_id,stream,revision,id),
 FOREIGN KEY(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
 REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256),
 FOREIGN KEY(workspace_id,work_version_id,spec_digest) REFERENCES work_versions(workspace_id,id,spec_digest),
 FOREIGN KEY(workspace_id,technical_result_id) REFERENCES workflow_job_results(workspace_id,id)
);
CREATE UNIQUE INDEX media_technical_result_once ON work_version_assessment_events(workspace_id,technical_result_id) WHERE stream='technical';
CREATE TABLE work_version_axis_heads (
 workspace_id uuid NOT NULL, work_version_id uuid NOT NULL, stream text NOT NULL,
 revision bigint NOT NULL CHECK(revision>0), event_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,work_version_id,stream),
 FOREIGN KEY(workspace_id,work_version_id,stream,revision,event_id)
 REFERENCES work_version_assessment_events(workspace_id,work_version_id,stream,revision,id)
);
CREATE TABLE work_version_assessment_outbox (
 workspace_id uuid NOT NULL, work_version_id uuid NOT NULL, stream text NOT NULL,
 revision bigint NOT NULL CHECK(revision>0), event_id uuid NOT NULL,
 kind text NOT NULL DEFAULT 'axis_changed' CHECK(kind='axis_changed'), occurred_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,event_id),
 FOREIGN KEY(workspace_id,work_version_id,stream,revision,event_id)
 REFERENCES work_version_assessment_events(workspace_id,work_version_id,stream,revision,id)
);
CREATE INDEX media_assessment_history ON work_version_assessment_events(workspace_id,work_version_id,recorded_at,id);

CREATE TRIGGER media_assessment_event_immutable BEFORE UPDATE OR DELETE ON work_version_assessment_events FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_assessment_event_no_truncate BEFORE TRUNCATE ON work_version_assessment_events FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_assessment_outbox_immutable BEFORE UPDATE OR DELETE ON work_version_assessment_outbox FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_assessment_outbox_no_truncate BEFORE TRUNCATE ON work_version_assessment_outbox FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_axis_head_no_delete BEFORE DELETE ON work_version_axis_heads FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_axis_head_no_truncate BEFORE TRUNCATE ON work_version_axis_heads FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
CREATE FUNCTION media_axis_head_monotonic() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF (TG_OP='INSERT' AND NEW.revision<>1) OR (TG_OP='UPDATE' AND (
  (to_jsonb(OLD)-ARRAY['revision','event_id']) IS DISTINCT FROM (to_jsonb(NEW)-ARRAY['revision','event_id'])
  OR NEW.revision<>OLD.revision+1 OR NEW.event_id=OLD.event_id)) THEN
  RAISE EXCEPTION 'MEDIA_ASSESSMENT_HEAD_CONFLICT';
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER media_axis_head_monotonic BEFORE INSERT OR UPDATE ON work_version_axis_heads FOR EACH ROW EXECUTE FUNCTION media_axis_head_monotonic();

CREATE FUNCTION media_assessment_complete() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 target_workspace uuid; target_version uuid; target_stream text; total bigint; last_revision bigint;
BEGIN
 target_workspace:=NEW.workspace_id;target_version:=NEW.work_version_id;target_stream:=NEW.stream;
 SELECT count(*),max(revision) INTO total,last_revision FROM work_version_assessment_events
 WHERE workspace_id=target_workspace AND work_version_id=target_version AND stream=target_stream;
 IF total<1 OR last_revision<>total OR NOT EXISTS(SELECT 1 FROM work_version_axis_heads h
  WHERE h.workspace_id=target_workspace AND h.work_version_id=target_version AND h.stream=target_stream AND h.revision=last_revision)
 OR EXISTS(SELECT 1 FROM work_version_assessment_events e WHERE e.workspace_id=target_workspace AND e.work_version_id=target_version AND e.stream=target_stream
  AND NOT EXISTS(SELECT 1 FROM work_version_assessment_outbox o WHERE o.workspace_id=e.workspace_id AND o.event_id=e.id))
 THEN RAISE EXCEPTION 'MEDIA_ASSESSMENT_INCOMPLETE'; END IF;
 RETURN NULL;
END$$;
CREATE CONSTRAINT TRIGGER media_assessment_complete AFTER INSERT ON work_version_assessment_events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION media_assessment_complete();
CREATE CONSTRAINT TRIGGER media_axis_head_complete AFTER INSERT OR UPDATE ON work_version_axis_heads DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION media_assessment_complete();

CREATE FUNCTION media_assessment_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 version work_versions%ROWTYPE; result workflow_job_results%ROWTYPE; job workflow_jobs%ROWTYPE;
BEGIN
 SELECT * INTO version FROM work_versions WHERE workspace_id=NEW.workspace_id AND id=NEW.work_version_id;
 IF version.id IS NULL OR NEW.occurred_at<version.created_at THEN RAISE EXCEPTION 'MEDIA_ASSESSMENT_SOURCE_INVALID'; END IF;
 IF NEW.stream='technical' THEN
  SELECT * INTO result FROM workflow_job_results WHERE workspace_id=NEW.workspace_id AND id=NEW.technical_result_id;
  SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=result.job_id;
  IF result.id IS NULL OR job.id IS NULL OR result.status<>NEW.state OR job.status<>'running'
   OR job.fence<>result.fence OR job.lease_owner IS DISTINCT FROM result.owner_id OR job.lease_until IS DISTINCT FROM result.lease_until
   OR result.lease_until<=clock_timestamp() OR NOT workflow_dag_job_eligible(NEW.workspace_id,job.id)
   OR NOT EXISTS(SELECT 1 FROM workflow_dags g JOIN workflow_dag_cycle_nodes n ON n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=g.current_cycle
    WHERE g.workspace_id=NEW.workspace_id AND g.id=version.graph_id AND n.node_key=version.node_key AND n.job_id=job.id AND n.reused_result_id IS NULL)
  THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
  IF NEW.state='succeeded' AND NOT EXISTS(SELECT 1 FROM workflow_dag_checkpoints c WHERE c.workspace_id=NEW.workspace_id AND c.result_id=result.id AND c.output_digest=NEW.file_sha256)
  THEN RAISE EXCEPTION 'MEDIA_ASSESSMENT_CHECKPOINT_REQUIRED'; END IF;
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER media_assessment_source_guard BEFORE INSERT ON work_version_assessment_events FOR EACH ROW EXECUTE FUNCTION media_assessment_source_guard();
