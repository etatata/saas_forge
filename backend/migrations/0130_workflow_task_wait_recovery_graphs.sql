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
 IF TG_TABLE_NAME='workflow_dags' AND job.kind NOT IN ('stage_start','storyboard_production') THEN
  IF job.kind<>'wait_recovery' OR NOT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_video_tasks t ON t.workspace_id=c.workspace_id AND t.id=c.video_task_id AND t.execution_scope_id=c.root_job_id
   WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.run_id AND c.root_job_id=source_job AND t.status IN ('queued','running')) THEN
   RAISE EXCEPTION 'WORKFLOW_DAG_ANCHOR_INVALID';
  END IF;
 END IF;
 RETURN NEW;
END $$;

CREATE FUNCTION workflow_task_wait_recovery_source_matches(wid uuid,run uuid,root uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_inputs c
   JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.video_task_id=c.video_task_id AND e.id=c.expiry_event_id
   JOIN workflow_dags old ON old.workspace_id=e.workspace_id AND old.root_job_id=e.scope_id AND old.current_cycle=e.cycle
   JOIN workflow_dag_cycles cycle ON cycle.workspace_id=old.workspace_id AND cycle.graph_id=old.id AND cycle.cycle=e.cycle
   JOIN workflow_runs r ON r.workspace_id=old.workspace_id AND r.id=old.run_id AND r.video_task_id=e.video_task_id AND r.project_id=c.project_id
   JOIN workflow_jobs j ON j.workspace_id=old.workspace_id AND j.run_id=old.run_id AND j.id=old.root_job_id
   LEFT JOIN workflow_storyboard_releases p ON p.workspace_id=old.workspace_id AND p.run_id=old.run_id AND p.job_id=old.root_job_id
   WHERE c.workspace_id=wid AND c.run_id=run AND c.root_job_id=root
    AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND cycle.status IN ('failed','canceled','succeeded')
    AND old.id::text=c.quote_scope->'source'->>'graphId' AND old.plan_digest=c.quote_scope->'source'->>'planDigest'
    AND old.root_job_id::text=c.quote_scope->'source'->>'rootJobId' AND old.root_result_id::text=c.quote_scope->'source'->>'rootResultId'
    AND old.run_id::text=c.quote_scope->'source'->>'runId' AND old.current_cycle::text=c.quote_scope->'source'->>'cycle'
    AND j.kind=c.quote_scope->'source'->>'commandKind' AND j.kind IN ('stage_start','storyboard_production')
    AND COALESCE(p.id,r.confirmation_id)::text=c.quote_scope->'source'->>'commandId'
    AND COALESCE(p.document_revision::text,r.project_revision::text)=c.quote_scope->'source'->>'commandRevision'
    AND COALESCE(p.document_digest,'')=c.quote_scope->'source'->>'commandDigest'
    AND jsonb_array_length(c.quote_scope->'source'->'nodes')=old.node_count
    AND NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n
     JOIN workflow_jobs child ON child.workspace_id=n.workspace_id AND child.run_id=n.run_id AND child.id=n.job_id
     LEFT JOIN workflow_job_results result ON result.workspace_id=child.workspace_id AND result.run_id=child.run_id AND result.job_id=child.id
     LEFT JOIN workflow_dag_checkpoints checkpoint ON checkpoint.workspace_id=result.workspace_id AND checkpoint.result_id=result.id
     WHERE n.workspace_id=old.workspace_id AND n.graph_id=old.id AND n.cycle=e.cycle
      AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(c.quote_scope->'source'->'nodes') frozen
       WHERE frozen->>'key'=n.node_key AND frozen->>'jobId'=n.job_id::text AND frozen->>'state'=child.status
        AND COALESCE(frozen->>'resultId','')=COALESCE(result.id::text,'')
        AND ((child.status='succeeded' AND checkpoint.result_id IS NOT NULL
          AND frozen->'checkpoint'->>'ResultID'=checkpoint.result_id::text
          AND frozen->'checkpoint'->>'InputDigest'=checkpoint.input_digest
          AND frozen->'checkpoint'->>'SpecDigest'=checkpoint.spec_digest
          AND frozen->'checkpoint'->>'OutputDigest'=checkpoint.output_digest)
         OR (child.status IN ('failed','canceled','dependency_failed') AND frozen->'checkpoint' IS NULL)))));
$$;

CREATE FUNCTION workflow_task_wait_recovery_source_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT workflow_task_wait_recovery_source_matches(NEW.workspace_id,NEW.run_id,NEW.root_job_id) THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_SOURCE_INVALID';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_original_source AFTER INSERT ON workflow_task_wait_recovery_commands
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_task_wait_recovery_source_guard();

CREATE FUNCTION workflow_task_wait_recovery_plan_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE terms jsonb; valid boolean;
BEGIN
 SELECT c.quote_scope INTO terms FROM workflow_task_wait_recovery_inputs c
  WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.run_id AND c.root_job_id=NEW.root_job_id;
 IF NOT FOUND THEN RETURN NULL; END IF;

 IF NOT workflow_task_wait_recovery_source_matches(NEW.workspace_id,NEW.run_id,NEW.root_job_id) THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_SOURCE_INVALID';
 END IF;

 WITH approved AS (
  SELECT item->>'nodeKey' AS node_key FROM jsonb_array_elements(terms->'demand'->'nodes') item
 ), expected_nodes AS (
  SELECT n.node_key,'wait_recovery_'||n.kind AS kind,n.input_digest,n.spec_digest
   FROM workflow_dag_nodes n
   JOIN workflow_dag_cycle_nodes c ON c.workspace_id=n.workspace_id AND c.graph_id=n.graph_id AND c.node_key=n.node_key
   JOIN workflow_jobs j ON j.workspace_id=c.workspace_id AND j.run_id=c.run_id AND j.id=c.job_id
   WHERE n.workspace_id=NEW.workspace_id AND n.graph_id=(terms->'source'->>'graphId')::uuid
    AND c.cycle=(terms->'source'->>'cycle')::bigint AND j.status IN ('failed','canceled','dependency_failed')
    AND (CASE terms->'source'->>'commandKind'
     WHEN 'stage_start' THEN n.kind='keyframe'
     WHEN 'storyboard_production' THEN n.kind IN ('compose','video')
     ELSE false END)
 ), actual_nodes AS (
  SELECT node_key,kind,input_digest,spec_digest FROM workflow_dag_nodes
   WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.id
 ), expected_edges AS (
  SELECT e.node_key,e.upstream_key FROM workflow_dag_edges e
   JOIN expected_nodes n ON n.node_key=e.node_key JOIN expected_nodes p ON p.node_key=e.upstream_key
   WHERE e.workspace_id=NEW.workspace_id AND e.graph_id=(terms->'source'->>'graphId')::uuid
 ), actual_edges AS (
  SELECT node_key,upstream_key FROM workflow_dag_edges WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.id
 ), expected_plan AS (
  -- Match NormalizeDAGPlan's JSON field order and bytewise key order. All
  -- dynamic values are ASCII keys, kinds or digests without whitespace.
  SELECT regexp_replace(json_build_object('Nodes',json_agg(json_build_object(
   'Key',n.node_key,'Kind',n.kind,'InputDigest',n.input_digest,'SpecDigest',n.spec_digest,
   'Parents',COALESCE((SELECT json_agg(e.upstream_key ORDER BY e.upstream_key COLLATE "C")
    FROM expected_edges e WHERE e.node_key=n.node_key),'[]'::json)) ORDER BY n.node_key COLLATE "C"))::text,'[[:space:]]','','g') AS payload
   FROM expected_nodes n
 )
 SELECT EXISTS(SELECT 1 FROM approved)
  AND NOT EXISTS(SELECT node_key FROM approved EXCEPT SELECT node_key FROM expected_nodes WHERE kind<>'wait_recovery_compose')
  AND NOT EXISTS(SELECT node_key FROM expected_nodes WHERE kind<>'wait_recovery_compose' EXCEPT SELECT node_key FROM approved)
  AND NOT EXISTS(SELECT * FROM expected_nodes EXCEPT SELECT * FROM actual_nodes)
  AND NOT EXISTS(SELECT * FROM actual_nodes EXCEPT SELECT * FROM expected_nodes)
  AND NOT EXISTS(SELECT * FROM expected_edges EXCEPT SELECT * FROM actual_edges)
  AND NOT EXISTS(SELECT * FROM actual_edges EXCEPT SELECT * FROM expected_edges)
  AND EXISTS(SELECT 1 FROM expected_plan WHERE encode(sha256(convert_to(payload,'UTF8')),'hex')=NEW.plan_digest)
 INTO valid;
 IF NOT valid THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_PLAN_INVALID'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_dag_plan AFTER INSERT ON workflow_dags
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_task_wait_recovery_plan_guard();

CREATE FUNCTION workflow_task_wait_recovery_node_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_dags g JOIN workflow_jobs j ON j.workspace_id=g.workspace_id AND j.id=g.root_job_id
  WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id AND j.kind='wait_recovery') THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_NODE_INVALID';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_recovery_dag_node BEFORE INSERT ON workflow_dag_nodes FOR EACH ROW
 WHEN (NEW.kind IN ('wait_recovery_keyframe','wait_recovery_video','wait_recovery_compose')) EXECUTE FUNCTION workflow_task_wait_recovery_node_guard();

CREATE FUNCTION workflow_task_wait_recovery_result_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM workflow_jobs j WHERE j.workspace_id=NEW.workspace_id AND j.id=NEW.job_id AND j.kind='wait_recovery')
  AND NOT EXISTS(SELECT 1 FROM workflow_dags g WHERE g.workspace_id=NEW.workspace_id AND g.run_id=NEW.run_id
    AND g.root_job_id=NEW.job_id AND g.root_result_id=NEW.id) THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_GRAPH_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_result_guard AFTER INSERT ON workflow_job_results
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.status='succeeded') EXECUTE FUNCTION workflow_task_wait_recovery_result_guard();
