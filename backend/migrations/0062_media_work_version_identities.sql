-- Preserve all existing files, accepted tasks and execution history. New work
-- identities are explicit; there is no historical version/output backfill.
ALTER TABLE creation_video_tasks ADD CONSTRAINT creation_work_source_identity
 UNIQUE(workspace_id,project_id,request_id,id,kind,variant_key);
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_work_source_identity
 UNIQUE(workspace_id,project_id,request_id,video_task_id,id);
ALTER TABLE file_versions ADD CONSTRAINT file_version_content_identity
 UNIQUE(workspace_id,file_id,id,state,sha256,byte_size);
ALTER TABLE workflow_dag_checkpoints ADD CONSTRAINT workflow_checkpoint_output_identity
 UNIQUE(workspace_id,result_id,output_digest);

CREATE TABLE works (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, project_id uuid NOT NULL,
 request_id uuid NOT NULL, video_task_id uuid NOT NULL,
 task_kind text NOT NULL CHECK(task_kind IN ('single','variant')), variant_key text NOT NULL,
 created_at timestamptz NOT NULL,
 CHECK((task_kind='single' AND variant_key='single') OR (task_kind='variant' AND char_length(variant_key) BETWEEN 1 AND 128)),
 UNIQUE(workspace_id,id), UNIQUE(workspace_id,video_task_id),
 UNIQUE(workspace_id,project_id,request_id,video_task_id,id),
 FOREIGN KEY(workspace_id,project_id,request_id,video_task_id,task_kind,variant_key)
 REFERENCES creation_video_tasks(workspace_id,project_id,request_id,id,kind,variant_key)
);
CREATE TABLE work_versions (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, work_id uuid NOT NULL,
 project_id uuid NOT NULL, request_id uuid NOT NULL, video_task_id uuid NOT NULL,
 compose_job_id uuid NOT NULL UNIQUE, ordinal bigint NOT NULL CHECK(ordinal>0),
 run_id uuid NOT NULL, graph_id uuid NOT NULL, node_key text NOT NULL,
 node_kind text NOT NULL DEFAULT 'compose' CHECK(node_kind='compose'),
 input_digest text NOT NULL CHECK(input_digest ~ '^[0-9a-f]{64}$'),
 spec_digest text NOT NULL CHECK(spec_digest ~ '^[0-9a-f]{64}$'), created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id), UNIQUE(workspace_id,work_id,ordinal),
 UNIQUE(workspace_id,graph_id,node_key),
 UNIQUE(workspace_id,id,run_id,graph_id,node_key),
 FOREIGN KEY(workspace_id,project_id,request_id,video_task_id,work_id)
 REFERENCES works(workspace_id,project_id,request_id,video_task_id,id),
 FOREIGN KEY(workspace_id,project_id,request_id,video_task_id,run_id)
 REFERENCES workflow_runs(workspace_id,project_id,request_id,video_task_id,id),
 FOREIGN KEY(workspace_id,run_id,graph_id) REFERENCES workflow_dags(workspace_id,run_id,id),
 FOREIGN KEY(workspace_id,graph_id,node_key,node_kind) REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key,kind),
 FOREIGN KEY(workspace_id,graph_id,node_key,input_digest,spec_digest)
 REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key,input_digest,spec_digest)
);
CREATE TABLE work_version_outputs (
 workspace_id uuid NOT NULL, work_version_id uuid NOT NULL,
 run_id uuid NOT NULL, graph_id uuid NOT NULL, node_key text NOT NULL,
 cycle bigint NOT NULL CHECK(cycle>0), job_id uuid NOT NULL,
 result_id uuid NOT NULL, fence bigint NOT NULL CHECK(fence>0),
 result_status text NOT NULL DEFAULT 'succeeded' CHECK(result_status='succeeded'),
 file_id uuid NOT NULL, file_version_id uuid NOT NULL,
 file_state text NOT NULL DEFAULT 'ready' CHECK(file_state='ready'),
 file_sha256 text NOT NULL CHECK(file_sha256 ~ '^[0-9a-f]{64}$'),
 byte_size bigint NOT NULL CHECK(byte_size>0), created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,work_version_id), UNIQUE(workspace_id,result_id),
 FOREIGN KEY(workspace_id,work_version_id,run_id,graph_id,node_key)
 REFERENCES work_versions(workspace_id,id,run_id,graph_id,node_key),
 FOREIGN KEY(workspace_id,graph_id,cycle,node_key,job_id)
 REFERENCES workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,node_key,job_id),
 FOREIGN KEY(workspace_id,run_id,job_id,fence,result_id,result_status)
 REFERENCES workflow_job_results(workspace_id,run_id,job_id,fence,id,status),
 FOREIGN KEY(workspace_id,result_id,file_sha256)
 REFERENCES workflow_dag_checkpoints(workspace_id,result_id,output_digest) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(workspace_id,file_id,file_version_id,file_state,file_sha256,byte_size)
 REFERENCES file_versions(workspace_id,file_id,id,state,sha256,byte_size)
);
CREATE INDEX work_versions_created ON work_versions(workspace_id,work_id,ordinal DESC);

CREATE FUNCTION media_identity_immutable() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 RAISE EXCEPTION 'MEDIA_IDENTITY_IMMUTABLE';
END$$;
CREATE TRIGGER media_works_immutable BEFORE UPDATE OR DELETE ON works FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_versions_immutable BEFORE UPDATE OR DELETE ON work_versions FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_outputs_immutable BEFORE UPDATE OR DELETE ON work_version_outputs FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_works_no_truncate BEFORE TRUNCATE ON works FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_versions_no_truncate BEFORE TRUNCATE ON work_versions FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_outputs_no_truncate BEFORE TRUNCATE ON work_version_outputs FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();

CREATE FUNCTION media_check_work_versions() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 target_workspace uuid; target_work uuid; total bigint; first_ordinal bigint; last_ordinal bigint;
BEGIN
 target_workspace:=NEW.workspace_id;
 IF TG_TABLE_NAME='works' THEN target_work:=NEW.id; ELSE target_work:=NEW.work_id; END IF;
 SELECT count(*),min(ordinal),max(ordinal) INTO total,first_ordinal,last_ordinal
 FROM work_versions WHERE workspace_id=target_workspace AND work_id=target_work;
 IF total<1 OR first_ordinal<>1 OR last_ordinal<>total THEN RAISE EXCEPTION 'MEDIA_WORK_VERSIONS_INCOMPLETE'; END IF;
 RETURN NULL;
END$$;
CREATE CONSTRAINT TRIGGER media_work_requires_version AFTER INSERT ON works DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION media_check_work_versions();
CREATE CONSTRAINT TRIGGER media_version_sequence AFTER INSERT ON work_versions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION media_check_work_versions();

CREATE FUNCTION media_validate_output_publication() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 result workflow_job_results%ROWTYPE; job workflow_jobs%ROWTYPE;
BEGIN
 SELECT * INTO result FROM workflow_job_results WHERE workspace_id=NEW.workspace_id AND id=NEW.result_id;
 SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=NEW.job_id;
 IF result.id IS NULL OR job.id IS NULL OR result.status<>'succeeded'
 OR job.status<>'running' OR job.fence<>result.fence OR job.lease_owner IS DISTINCT FROM result.owner_id
 OR job.lease_until IS DISTINCT FROM result.lease_until OR result.lease_until<=clock_timestamp()
 OR NOT workflow_dag_job_eligible(NEW.workspace_id,NEW.job_id)
 OR NOT EXISTS(SELECT 1 FROM workflow_dags g JOIN workflow_dag_cycle_nodes n ON n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=g.current_cycle
   WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id AND g.current_cycle=NEW.cycle
   AND n.node_key=NEW.node_key AND n.job_id=NEW.job_id AND n.reused_result_id IS NULL)
 THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF NEW.created_at<result.created_at THEN RAISE EXCEPTION 'MEDIA_OUTPUT_TIME_INVALID'; END IF;
 IF NOT EXISTS(SELECT 1 FROM file_versions v WHERE v.workspace_id=NEW.workspace_id AND v.file_id=NEW.file_id AND v.id=NEW.file_version_id AND v.state='ready' AND v.media->>'kind'='video')
 THEN RAISE EXCEPTION 'MEDIA_OUTPUT_FILE_NOT_VIDEO'; END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER media_output_live_source BEFORE INSERT ON work_version_outputs FOR EACH ROW EXECUTE FUNCTION media_validate_output_publication();
