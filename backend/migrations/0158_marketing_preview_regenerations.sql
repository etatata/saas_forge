CREATE TABLE billing_marketing_preview_regenerations (
 workspace_id uuid NOT NULL,
 budget_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 root_job_id uuid NOT NULL,
 source_root_job_id uuid NOT NULL,
 source_output_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 action_digest text NOT NULL CHECK(action_digest ~ '^[0-9a-f]{64}$'),
 kind text NOT NULL CHECK(kind IN ('script_and_storyboard','keyframe')),
 target_key text NOT NULL,
 CHECK((kind='script_and_storyboard' AND target_key='') OR (kind='keyframe' AND target_key<>'')),
 CHECK(root_job_id<>source_root_job_id),
 PRIMARY KEY(workspace_id,root_job_id),
 UNIQUE(workspace_id,actor_id,action_digest),
 FOREIGN KEY(workspace_id,budget_id) REFERENCES billing_marketing_budgets(workspace_id,id),
 FOREIGN KEY(workspace_id,video_task_id,root_job_id) REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(workspace_id,video_task_id,source_root_job_id) REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id)
);
CREATE INDEX billing_preview_regeneration_budget_count ON billing_marketing_preview_regenerations(workspace_id,budget_id,kind,target_key);
CREATE TRIGGER billing_preview_regeneration_immutable BEFORE UPDATE OR DELETE ON billing_marketing_preview_regenerations FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER billing_preview_regeneration_no_truncate BEFORE TRUNCATE ON billing_marketing_preview_regenerations FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();

CREATE FUNCTION billing_preview_regeneration_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM billing_marketing_budgets b
  JOIN creation_task_execution_scopes source ON source.workspace_id=b.workspace_id
   AND source.video_task_id=b.video_task_id AND source.root_job_id=NEW.source_root_job_id
  JOIN creation_task_execution_scopes target ON target.workspace_id=b.workspace_id
   AND target.video_task_id=b.video_task_id AND target.root_job_id=NEW.root_job_id
  JOIN creation_stage_outputs output ON output.workspace_id=source.workspace_id
   AND output.project_id=source.project_id AND output.task_id=source.video_task_id
   AND output.request_id=source.request_id AND output.id=NEW.source_output_id
  JOIN creation_stage_publications publication ON publication.workspace_id=output.workspace_id AND publication.output_id=output.id
  WHERE b.workspace_id=NEW.workspace_id AND b.id=NEW.budget_id AND b.video_task_id=NEW.video_task_id
   AND source.phase='preview' AND target.phase='preview' AND target.command_kind='marketing_regeneration'
   AND source.sequence<target.sequence
   AND ((NEW.kind='script_and_storyboard' AND output.kind='script')
     OR (NEW.kind='keyframe' AND output.kind='keyframe' AND output.item_key=NEW.target_key))
 ) THEN RAISE EXCEPTION 'BILLING_PREVIEW_REGENERATION_SOURCE_INVALID'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_preview_regeneration_source_check AFTER INSERT ON billing_marketing_preview_regenerations
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_preview_regeneration_source();

ALTER TABLE workflow_jobs DROP CONSTRAINT workflow_jobs_command_shape,
 ADD CONSTRAINT workflow_jobs_command_shape CHECK(
  (kind IN ('stage_start','wait_recovery') AND job_key='stage_start') OR
  (kind='marketing_regeneration' AND job_key='regenerate:'||id::text) OR
  (kind='storyboard_production' AND job_key ~ '^storyboard:[0-9a-f-]{36}$') OR
  (job_key ~ '^dag:[0-9a-f-]{36}:[1-9][0-9]*:[A-Za-z0-9][A-Za-z0-9_-]{0,63}$'
   AND kind ~ '^[a-z][a-z0-9_]{0,63}$' AND kind NOT IN ('stage_start','storyboard_production','wait_recovery','marketing_regeneration')));

ALTER TABLE workflow_outbox DROP CONSTRAINT workflow_outbox_kind_check, DROP CONSTRAINT workflow_outbox_result_shape;
ALTER TABLE workflow_outbox ADD CONSTRAINT workflow_outbox_kind_check CHECK(kind IN ('run_ready','job_result','storyboard_ready','regeneration_ready')),
 ADD CONSTRAINT workflow_outbox_result_shape CHECK((kind IN ('run_ready','storyboard_ready','regeneration_ready') AND job_fence IS NULL AND job_result_id IS NULL) OR (kind='job_result' AND job_fence IS NOT NULL AND job_result_id IS NOT NULL));
CREATE UNIQUE INDEX workflow_regeneration_ready_once ON workflow_outbox(workspace_id,job_id) WHERE kind='regeneration_ready';

CREATE FUNCTION workflow_regeneration_job_integrity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN billing_marketing_budgets b ON b.workspace_id=a.workspace_id AND b.id=a.budget_id AND b.video_task_id=a.video_task_id
  JOIN workflow_runs r ON r.workspace_id=b.workspace_id AND r.project_id=b.project_id AND r.video_task_id=b.video_task_id AND r.billing_unit_id=b.base_unit_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id AND s.run_id=r.id
  JOIN workflow_outbox o ON o.workspace_id=s.workspace_id AND o.run_id=s.run_id AND o.job_id=s.root_job_id AND o.kind='regeneration_ready'
  WHERE a.workspace_id=NEW.workspace_id AND a.root_job_id=NEW.id AND r.id=NEW.run_id AND s.phase='preview' AND s.command_kind='marketing_regeneration'
   AND s.command_id=r.confirmation_id
 ) THEN RAISE EXCEPTION 'WORKFLOW_REGENERATION_SCOPE_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_regeneration_job_complete AFTER INSERT ON workflow_jobs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 WHEN (NEW.kind='marketing_regeneration' AND NEW.job_key LIKE 'regenerate:%') EXECUTE FUNCTION workflow_regeneration_job_integrity();

ALTER TABLE creation_task_execution_scopes DROP CONSTRAINT creation_task_execution_scopes_command_kind_check,
 ADD CONSTRAINT creation_task_execution_scopes_command_kind_check CHECK(command_kind IN ('stage_start','storyboard_production','wait_recovery','marketing_regeneration'));

CREATE OR REPLACE VIEW workflow_ai_control_job_sources AS
 SELECT workspace_id,id,run_id,kind FROM workflow_jobs
 UNION ALL
 SELECT workspace_id,id,run_id,kind FROM workflow_jobs WHERE false;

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
 IF TG_TABLE_NAME='workflow_dags' AND job.kind NOT IN ('stage_start','storyboard_production','marketing_regeneration') THEN
  IF job.kind<>'wait_recovery' OR NOT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_video_tasks t ON t.workspace_id=c.workspace_id AND t.id=c.video_task_id AND t.execution_scope_id=c.root_job_id
   WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.run_id AND c.root_job_id=source_job AND t.status IN ('queued','running')) THEN
   RAISE EXCEPTION 'WORKFLOW_DAG_ANCHOR_INVALID';
  END IF;
 END IF;
 RETURN NEW;
END $$;
