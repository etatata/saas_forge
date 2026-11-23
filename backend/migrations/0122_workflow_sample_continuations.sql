CREATE TABLE workflow_sample_continuations (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 release_id uuid NOT NULL,
 sample_graph_id uuid NOT NULL,
 sample_version_id uuid NOT NULL,
 sample_job_id uuid NOT NULL,
 sample_result_id uuid NOT NULL,
 file_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 file_sha256 text NOT NULL,
 graph_id uuid NOT NULL,
 plan_digest text NOT NULL CHECK(plan_digest ~ '^[0-9a-f]{64}$'),
 document jsonb NOT NULL,
 created_at timestamptz NOT NULL,
 build_txid bigint NOT NULL DEFAULT txid_current(),
 build_started_at timestamptz NOT NULL DEFAULT transaction_timestamp(),
 UNIQUE(workspace_id,id), UNIQUE(workspace_id,release_id), UNIQUE(workspace_id,graph_id),
 FOREIGN KEY(workspace_id,release_id) REFERENCES workflow_storyboard_releases(workspace_id,id),
 FOREIGN KEY(workspace_id,sample_graph_id) REFERENCES workflow_dags(workspace_id,id),
 FOREIGN KEY(workspace_id,sample_result_id) REFERENCES workflow_job_results(workspace_id,id),
 FOREIGN KEY(workspace_id,sample_version_id,file_id,file_version_id,file_sha256)
 REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256),
 FOREIGN KEY(workspace_id,graph_id) REFERENCES workflow_dags(workspace_id,id) DEFERRABLE INITIALLY DEFERRED,
 CHECK(COALESCE(document->>'ID'=id::text AND document->>'ActorID'=actor_id::text
  AND document->>'GraphID'=graph_id::text AND document->>'PlanDigest'=plan_digest
  AND (document->>'CreatedAt')::timestamptz=created_at AND document->'Source'->>'WorkspaceID'=workspace_id::text
  AND document->'Source'->>'ReleaseID'=release_id::text AND document->'Source'->>'SampleGraphID'=sample_graph_id::text
  AND document->'Source'->>'SampleVersionID'=sample_version_id::text AND document->'Source'->>'SampleJobID'=sample_job_id::text
  AND document->'Source'->>'SampleResultID'=sample_result_id::text AND document->'Source'->'Sample'->>'FileID'=file_id::text
  AND document->'Source'->'Sample'->>'VersionID'=file_version_id::text AND document->'Source'->'Sample'->>'SHA256'=file_sha256,false))
);

ALTER TABLE workflow_dags ADD COLUMN sample_continuation_id uuid;
ALTER TABLE workflow_dags ADD CONSTRAINT workflow_dag_sample_continuation_fk
 FOREIGN KEY(workspace_id,sample_continuation_id) REFERENCES workflow_sample_continuations(workspace_id,id);
CREATE UNIQUE INDEX workflow_dag_sample_continuation_once ON workflow_dags(workspace_id,sample_continuation_id)
 WHERE sample_continuation_id IS NOT NULL;

-- Continue can persist the plan before 8.8.3 registers reuse and accounting.
-- Keep those jobs out of ordinary lease acquisition until they can execute.
CREATE OR REPLACE FUNCTION workflow_dag_job_eligible(wid uuid,jid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN j.job_key LIKE 'dag:%' THEN EXISTS(
 SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
 WHERE n.workspace_id=wid AND n.job_id=jid AND n.reused_result_id IS NULL AND g.current_cycle=n.cycle AND n.state IN ('ready','running')
 AND g.sample_continuation_id IS NULL
 AND NOT EXISTS(SELECT 1 FROM workflow_dag_edges e JOIN workflow_dag_cycle_nodes p ON p.workspace_id=e.workspace_id AND p.graph_id=e.graph_id AND p.cycle=n.cycle AND p.node_key=e.upstream_key WHERE e.workspace_id=n.workspace_id AND e.graph_id=n.graph_id AND e.node_key=n.node_key AND p.state<>'succeeded')) ELSE true END
 FROM workflow_jobs j WHERE j.workspace_id=wid AND j.id=jid
$$;

CREATE TABLE workflow_sample_continuation_actions (
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 action_id uuid NOT NULL,
 continuation_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,actor_id,action_id),
 FOREIGN KEY(workspace_id,continuation_id) REFERENCES workflow_sample_continuations(workspace_id,id)
);

CREATE FUNCTION workflow_sample_continuation_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_dags g JOIN workflow_dag_outbox o
  ON o.workspace_id=g.workspace_id AND o.graph_id=g.id AND o.cycle=1 AND o.revision=1 AND o.kind='cycle_ready'
  JOIN workflow_sample_continuation_actions a ON a.workspace_id=g.workspace_id AND a.continuation_id=g.sample_continuation_id
  WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id AND g.sample_continuation_id=NEW.id AND a.actor_id=NEW.actor_id) THEN
  RAISE EXCEPTION 'WORKFLOW_SAMPLE_CONTINUATION_INCOMPLETE';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_sample_continuation_complete AFTER INSERT ON workflow_sample_continuations
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_sample_continuation_complete();

CREATE TRIGGER workflow_sample_continuation_immutable BEFORE UPDATE OR DELETE ON workflow_sample_continuations
 FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_sample_continuation_no_truncate BEFORE TRUNCATE ON workflow_sample_continuations
 FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_sample_continuation_action_immutable BEFORE UPDATE OR DELETE ON workflow_sample_continuation_actions
 FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_sample_continuation_action_no_truncate BEFORE TRUNCATE ON workflow_sample_continuation_actions
 FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();

-- The new anchor is a previously committed sample result and the merchant
-- authorization in this exact transaction. Ordinary publication still needs
-- the live lease and cannot use the alternate anchor.
CREATE OR REPLACE FUNCTION workflow_dag_publish_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE result workflow_job_results%ROWTYPE; job workflow_jobs%ROWTYPE; source_job uuid; source_result uuid; continuation uuid;
BEGIN
 IF TG_TABLE_NAME='workflow_dags' THEN
  source_job:=NEW.root_job_id; source_result:=NEW.root_result_id;
  continuation:=NEW.sample_continuation_id;
 ELSE
  source_job:=NEW.job_id; source_result:=NEW.result_id;
 END IF;
 IF continuation IS NOT NULL THEN
  IF NOT EXISTS(SELECT 1 FROM workflow_sample_continuations c
   JOIN workflow_dags s ON s.workspace_id=c.workspace_id AND s.id=c.sample_graph_id
   JOIN workflow_storyboard_releases r ON r.workspace_id=s.workspace_id AND r.job_id=s.root_job_id AND r.id=c.release_id
   JOIN work_versions v ON v.workspace_id=s.workspace_id AND v.graph_id=s.id AND v.id=c.sample_version_id
   JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
   JOIN workflow_job_results j ON j.workspace_id=o.workspace_id AND j.id=o.result_id AND j.job_id=o.job_id
   JOIN workflow_jobs k ON k.workspace_id=j.workspace_id AND k.id=j.job_id
   WHERE c.workspace_id=NEW.workspace_id AND c.id=continuation AND c.graph_id=NEW.id
    AND c.plan_digest=NEW.plan_digest AND s.run_id=NEW.run_id AND r.run_id=NEW.run_id
    AND c.build_txid=txid_current() AND c.build_started_at=transaction_timestamp()
    AND v.node_key='compose_sample' AND v.production_range->>'purpose'='sample'
    AND c.document->'Source'->>'SpecDigest'=v.spec_digest AND c.document->'Source'->>'BudgetID'=r.budget_id::text
    AND c.document->'Source'->>'DocumentRevision'=r.document_revision::text AND c.document->'Source'->>'DocumentDigest'=r.document_digest
    AND c.document->'Source'->>'TaskID'=r.video_task_id::text AND c.document->'Source'->>'ProjectID'=r.project_id::text
    AND (r.production_scope->>'firstEndMs')::bigint < (r.production_scope->>'durationMs')::bigint
    AND c.document->'Source'->'Production'=r.production_scope
    AND (c.document->'Source'->>'SampleCycle')::bigint=s.current_cycle
    AND c.sample_job_id=source_job AND c.sample_result_id=source_result
    AND j.id=source_result AND j.job_id=source_job AND j.run_id=NEW.run_id AND j.fence=NEW.root_fence
    AND k.kind='compose' AND k.status='succeeded' AND j.status='succeeded'
    AND EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_dag_checkpoints p
      ON p.workspace_id=n.workspace_id AND p.graph_id=n.graph_id AND p.node_key=n.node_key AND p.job_id=n.job_id
      WHERE n.workspace_id=s.workspace_id AND n.graph_id=s.id AND n.cycle=s.current_cycle
       AND n.node_key='compose_sample' AND n.job_id=j.job_id AND p.result_id=j.id AND p.output_digest=c.file_sha256)
    AND jsonb_array_length(c.document->'Source'->'Reused')=(r.production_scope->>'firstShotCount')::integer
    AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(c.document->'Source'->'Reused') WITH ORDINALITY AS reused(shot,position)
      WHERE NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n
       JOIN workflow_dag_checkpoints p ON p.workspace_id=n.workspace_id AND p.graph_id=n.graph_id AND p.node_key=n.node_key AND p.job_id=n.job_id
       JOIN creation_stage_publications pub ON pub.workspace_id=p.workspace_id AND pub.job_id=p.job_id AND pub.result_id=p.result_id
       JOIN creation_stage_outputs stage ON stage.workspace_id=pub.workspace_id AND stage.id=pub.output_id
       WHERE n.workspace_id=s.workspace_id AND n.graph_id=s.id AND n.cycle=s.current_cycle AND n.kind='video'
        AND n.node_key='video_'||(reused.position-1)::text AND n.node_key=reused.shot->>'NodeKey'
        AND n.job_id::text=reused.shot->>'JobID' AND p.result_id::text=reused.shot->>'ResultID'
        AND stage.id::text=reused.shot->>'OutputID' AND stage.digest=p.output_digest AND stage.digest=reused.shot->>'OutputDigest'
        AND stage.file_id::text=reused.shot->'File'->>'FileID' AND stage.file_version_id::text=reused.shot->'File'->>'VersionID'
        AND stage.digest=reused.shot->'File'->>'SHA256'))) THEN
   RAISE EXCEPTION 'WORKFLOW_SAMPLE_CONTINUATION_ANCHOR_INVALID';
  END IF;
  RETURN NEW;
 END IF;
 SELECT * INTO result FROM workflow_job_results WHERE workspace_id=NEW.workspace_id AND id=source_result AND job_id=source_job AND status='succeeded';
 SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=source_job FOR UPDATE;
 IF result.id IS NULL OR job.id IS NULL OR job.status<>'running' OR job.fence<>result.fence OR job.lease_owner IS DISTINCT FROM result.owner_id OR job.lease_until IS DISTINCT FROM result.lease_until OR result.lease_until<=clock_timestamp() OR NOT workflow_dag_job_eligible(NEW.workspace_id,source_job) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF TG_TABLE_NAME='workflow_dags' AND job.kind NOT IN ('stage_start','storyboard_production') THEN RAISE EXCEPTION 'WORKFLOW_DAG_ANCHOR_INVALID'; END IF;
 RETURN NEW;
END $$;
