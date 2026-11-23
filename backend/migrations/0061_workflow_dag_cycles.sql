-- DAG scopes are rooted in one confirmed command's successful fenced result.
-- Existing commands are not backfilled or assigned invented graph identities.
ALTER TABLE workflow_jobs ADD CONSTRAINT workflow_job_kind_identity UNIQUE(workspace_id,run_id,id,kind);
ALTER TABLE workflow_outbox ADD CONSTRAINT workflow_outbox_source_identity UNIQUE(workspace_id,run_id,job_id,id);
ALTER TABLE workflow_jobs DROP CONSTRAINT workflow_jobs_command_shape, DROP CONSTRAINT workflow_jobs_status_check;
ALTER TABLE workflow_jobs ADD CONSTRAINT workflow_jobs_status_check CHECK(status IN ('queued','running','succeeded','failed','canceled','dependency_failed')),
 ADD CONSTRAINT workflow_jobs_command_shape CHECK(
 (kind='stage_start' AND job_key='stage_start') OR
 (kind='storyboard_production' AND job_key ~ '^storyboard:[0-9a-f-]{36}$') OR
 (job_key ~ '^dag:[0-9a-f-]{36}:[1-9][0-9]*:[A-Za-z0-9][A-Za-z0-9_-]{0,63}$' AND kind ~ '^[a-z][a-z0-9_]{0,63}$' AND kind NOT IN ('stage_start','storyboard_production')));

CREATE TABLE workflow_dags (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, run_id uuid NOT NULL,
 root_job_id uuid NOT NULL, root_result_id uuid NOT NULL, root_fence bigint NOT NULL,
 root_status text NOT NULL DEFAULT 'succeeded' CHECK(root_status='succeeded'),
 plan_digest text NOT NULL CHECK(plan_digest ~ '^[0-9a-f]{64}$'),
 node_count integer NOT NULL CHECK(node_count BETWEEN 1 AND 1024),
 edge_count integer NOT NULL CHECK(edge_count BETWEEN 0 AND 8192),
 current_cycle bigint NOT NULL CHECK(current_cycle>0), revision bigint NOT NULL CHECK(revision>0),
 created_at timestamptz NOT NULL,
 build_txid bigint NOT NULL DEFAULT txid_current(), build_started_at timestamptz NOT NULL DEFAULT transaction_timestamp(),
 UNIQUE(workspace_id,id), UNIQUE(workspace_id,run_id,id), UNIQUE(workspace_id,root_job_id),
 FOREIGN KEY(workspace_id,run_id,root_job_id,root_fence,root_result_id,root_status)
 REFERENCES workflow_job_results(workspace_id,run_id,job_id,fence,id,status)
);
CREATE TABLE workflow_dag_nodes (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, node_key text NOT NULL CHECK(node_key ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$'),
 kind text NOT NULL CHECK(kind ~ '^[a-z][a-z0-9_]{0,63}$' AND kind NOT IN ('stage_start','storyboard_production')),
 input_digest text NOT NULL CHECK(input_digest ~ '^[0-9a-f]{64}$'), spec_digest text NOT NULL CHECK(spec_digest ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(workspace_id,graph_id,node_key), UNIQUE(workspace_id,graph_id,node_key,kind),
 UNIQUE(workspace_id,graph_id,node_key,input_digest,spec_digest),
 FOREIGN KEY(workspace_id,graph_id) REFERENCES workflow_dags(workspace_id,id)
);
CREATE TABLE workflow_dag_edges (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, node_key text NOT NULL, upstream_key text NOT NULL,
 PRIMARY KEY(workspace_id,graph_id,node_key,upstream_key), CHECK(node_key<>upstream_key),
 FOREIGN KEY(workspace_id,graph_id,node_key) REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key),
 FOREIGN KEY(workspace_id,graph_id,upstream_key) REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key)
);
CREATE TABLE workflow_dag_cycles (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL CHECK(cycle>0), source_cycle bigint,
 status text NOT NULL CHECK(status IN ('queued','running','succeeded','failed','canceled')),
 created_at timestamptz NOT NULL,
 build_txid bigint NOT NULL DEFAULT txid_current(), build_started_at timestamptz NOT NULL DEFAULT transaction_timestamp(),
 PRIMARY KEY(workspace_id,graph_id,cycle),
 CHECK((cycle=1 AND source_cycle IS NULL) OR (cycle>1 AND source_cycle=cycle-1)),
 FOREIGN KEY(workspace_id,graph_id) REFERENCES workflow_dags(workspace_id,id),
 FOREIGN KEY(workspace_id,graph_id,source_cycle) REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle)
);
ALTER TABLE workflow_dags ADD CONSTRAINT workflow_dag_current_cycle_fk FOREIGN KEY(workspace_id,id,current_cycle)
 REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle) DEFERRABLE INITIALLY DEFERRED;
CREATE TABLE workflow_dag_cycle_nodes (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL, run_id uuid NOT NULL,
 node_key text NOT NULL, kind text NOT NULL, job_id uuid NOT NULL, reused_result_id uuid,
 state text NOT NULL CHECK(state IN ('blocked','ready','running','succeeded','failed','canceled','dependency_failed')),
 PRIMARY KEY(workspace_id,graph_id,cycle,node_key), UNIQUE(workspace_id,graph_id,cycle,job_id),
 UNIQUE(workspace_id,graph_id,cycle,node_key,job_id),
 UNIQUE(workspace_id,graph_id,cycle,node_key,state),
 CHECK(reused_result_id IS NULL OR (cycle>1 AND state='succeeded')),
 FOREIGN KEY(workspace_id,graph_id,cycle) REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle),
 FOREIGN KEY(workspace_id,run_id,graph_id) REFERENCES workflow_dags(workspace_id,run_id,id),
 FOREIGN KEY(workspace_id,graph_id,node_key,kind) REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key,kind),
 FOREIGN KEY(workspace_id,run_id,job_id,kind) REFERENCES workflow_jobs(workspace_id,run_id,id,kind)
);
CREATE UNIQUE INDEX workflow_dag_job_origin ON workflow_dag_cycle_nodes(workspace_id,job_id) WHERE reused_result_id IS NULL;
CREATE TABLE workflow_dag_checkpoints (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL, node_key text NOT NULL,
 run_id uuid NOT NULL, job_id uuid NOT NULL, result_id uuid NOT NULL, fence bigint NOT NULL,
 status text NOT NULL DEFAULT 'succeeded' CHECK(status='succeeded'),
 input_digest text NOT NULL, spec_digest text NOT NULL, output_digest text NOT NULL CHECK(output_digest ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,result_id), UNIQUE(workspace_id,graph_id,node_key,job_id,result_id),
 FOREIGN KEY(workspace_id,graph_id,cycle,node_key,job_id) REFERENCES workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,node_key,job_id),
 FOREIGN KEY(workspace_id,graph_id,node_key,input_digest,spec_digest) REFERENCES workflow_dag_nodes(workspace_id,graph_id,node_key,input_digest,spec_digest),
 FOREIGN KEY(workspace_id,run_id,job_id,fence,result_id,status) REFERENCES workflow_job_results(workspace_id,run_id,job_id,fence,id,status)
);
ALTER TABLE workflow_dag_cycle_nodes ADD CONSTRAINT workflow_dag_reused_checkpoint_fk
 FOREIGN KEY(workspace_id,graph_id,node_key,job_id,reused_result_id) REFERENCES workflow_dag_checkpoints(workspace_id,graph_id,node_key,job_id,result_id);
CREATE TABLE workflow_dag_dependency_closures (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL, node_key text NOT NULL, job_id uuid NOT NULL,
 upstream_key text NOT NULL, upstream_state text NOT NULL CHECK(upstream_state IN ('failed','canceled','dependency_failed')),
 reason_code text NOT NULL DEFAULT 'UPSTREAM_UNAVAILABLE' CHECK(reason_code='UPSTREAM_UNAVAILABLE'), created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,graph_id,cycle,node_key),
 FOREIGN KEY(workspace_id,graph_id,cycle,node_key,job_id) REFERENCES workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,node_key,job_id),
 FOREIGN KEY(workspace_id,graph_id,node_key,upstream_key) REFERENCES workflow_dag_edges(workspace_id,graph_id,node_key,upstream_key),
 FOREIGN KEY(workspace_id,graph_id,cycle,upstream_key,upstream_state) REFERENCES workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,node_key,state)
);
CREATE TABLE workflow_dag_inbox (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL,
 run_id uuid NOT NULL, job_id uuid NOT NULL, event_id uuid NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('applied','stale')), processed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,graph_id,cycle,event_id),
 FOREIGN KEY(workspace_id,graph_id,cycle,job_id) REFERENCES workflow_dag_cycle_nodes(workspace_id,graph_id,cycle,job_id),
 FOREIGN KEY(workspace_id,run_id,job_id,event_id) REFERENCES workflow_outbox(workspace_id,run_id,job_id,id)
);
CREATE TABLE workflow_dag_outbox (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, graph_id uuid NOT NULL, cycle bigint NOT NULL, revision bigint NOT NULL,
 kind text NOT NULL CHECK(kind IN ('cycle_ready','cycle_progressed')), occurred_at timestamptz NOT NULL,
 UNIQUE(workspace_id,graph_id,revision),
 FOREIGN KEY(workspace_id,graph_id,cycle) REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle)
);
CREATE TABLE workflow_dag_recoveries (
 workspace_id uuid NOT NULL, graph_id uuid NOT NULL, action_id uuid NOT NULL, actor_id uuid NOT NULL,
 source_cycle bigint NOT NULL, target_cycle bigint NOT NULL, created_at timestamptz NOT NULL,
 CHECK(target_cycle=source_cycle+1), PRIMARY KEY(workspace_id,graph_id,action_id),
 UNIQUE(workspace_id,graph_id,target_cycle),
 FOREIGN KEY(workspace_id,graph_id,source_cycle) REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle),
 FOREIGN KEY(workspace_id,graph_id,target_cycle) REFERENCES workflow_dag_cycles(workspace_id,graph_id,cycle)
);

CREATE FUNCTION workflow_dag_validate_cycle() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE g workflow_dags%ROWTYPE; bad boolean;
BEGIN
 SELECT * INTO g FROM workflow_dags WHERE workspace_id=NEW.workspace_id AND id=NEW.graph_id;
 IF TG_OP='INSERT' AND (g.current_cycle<NEW.cycle OR (NEW.cycle>1 AND NOT EXISTS(SELECT 1 FROM workflow_dag_recoveries r WHERE r.workspace_id=NEW.workspace_id AND r.graph_id=NEW.graph_id AND r.target_cycle=NEW.cycle))) THEN RAISE EXCEPTION 'WORKFLOW_DAG_RECOVERY_REQUIRED'; END IF;
 IF (SELECT count(*) FROM workflow_dag_nodes WHERE workspace_id=g.workspace_id AND graph_id=g.id)<>g.node_count
 OR (SELECT count(*) FROM workflow_dag_edges WHERE workspace_id=g.workspace_id AND graph_id=g.id)<>g.edge_count
 OR (SELECT count(*) FROM workflow_dag_cycle_nodes WHERE workspace_id=g.workspace_id AND graph_id=g.id AND cycle=NEW.cycle)<>g.node_count THEN RAISE EXCEPTION 'WORKFLOW_DAG_INCOMPLETE'; END IF;
 WITH RECURSIVE reach(src,dst) AS (
  SELECT node_key,upstream_key FROM workflow_dag_edges WHERE workspace_id=g.workspace_id AND graph_id=g.id
  UNION SELECT r.src,e.upstream_key FROM reach r JOIN workflow_dag_edges e ON e.workspace_id=g.workspace_id AND e.graph_id=g.id AND e.node_key=r.dst
 ) SELECT EXISTS(SELECT 1 FROM reach WHERE src=dst) INTO bad;
 IF bad THEN RAISE EXCEPTION 'WORKFLOW_DAG_CYCLE'; END IF;
 IF EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_jobs j ON j.workspace_id=n.workspace_id AND j.id=n.job_id
 WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND
 ((n.reused_result_id IS NULL AND j.job_key<>'dag:'||g.id::text||':'||n.cycle::text||':'||n.node_key)
 OR (n.reused_result_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM workflow_dag_checkpoints c WHERE c.workspace_id=n.workspace_id AND c.result_id=n.reused_result_id AND c.cycle<n.cycle)))) THEN RAISE EXCEPTION 'WORKFLOW_DAG_NODE_IDENTITY'; END IF;
 IF EXISTS(SELECT 1 FROM workflow_dag_cycles c WHERE c.workspace_id=g.workspace_id AND c.graph_id=g.id AND c.cycle=NEW.cycle AND c.status IN ('succeeded','failed','canceled'))
 AND EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_jobs j ON j.workspace_id=n.workspace_id AND j.id=n.job_id WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND (n.state NOT IN ('succeeded','failed','canceled','dependency_failed') OR n.state<>j.status)) THEN RAISE EXCEPTION 'WORKFLOW_DAG_NOT_TERMINAL'; END IF;
 IF EXISTS(SELECT 1 FROM workflow_dag_cycles c WHERE c.workspace_id=g.workspace_id AND c.graph_id=g.id AND c.cycle=NEW.cycle AND
 ((c.status='succeeded' AND EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND n.state<>'succeeded'))
 OR (c.status='failed' AND NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND n.state IN ('failed','dependency_failed')))
 OR (c.status='canceled' AND (NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND n.state='canceled') OR EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n WHERE n.workspace_id=g.workspace_id AND n.graph_id=g.id AND n.cycle=NEW.cycle AND n.state IN ('failed','dependency_failed')))))) THEN RAISE EXCEPTION 'WORKFLOW_DAG_TERMINAL_MISMATCH'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_dag_cycle_complete AFTER INSERT OR UPDATE ON workflow_dag_cycles DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_dag_validate_cycle();

CREATE FUNCTION workflow_dag_job_eligible(wid uuid,jid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN j.job_key LIKE 'dag:%' THEN EXISTS(
 SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id
 WHERE n.workspace_id=wid AND n.job_id=jid AND n.reused_result_id IS NULL AND g.current_cycle=n.cycle AND n.state IN ('ready','running')
 AND NOT EXISTS(SELECT 1 FROM workflow_dag_edges e JOIN workflow_dag_cycle_nodes p ON p.workspace_id=e.workspace_id AND p.graph_id=e.graph_id AND p.cycle=n.cycle AND p.node_key=e.upstream_key WHERE e.workspace_id=n.workspace_id AND e.graph_id=n.graph_id AND e.node_key=n.node_key AND p.state<>'succeeded')) ELSE true END
 FROM workflow_jobs j WHERE j.workspace_id=wid AND j.id=jid
$$;
CREATE FUNCTION workflow_dag_job_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF OLD.status='dependency_failed' AND NEW.status<>OLD.status THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF NEW.status='running' AND NOT workflow_dag_job_eligible(NEW.workspace_id,NEW.id) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF NEW.status='dependency_failed' AND OLD.status<>NEW.status AND
 (OLD.status<>'queued' OR OLD.fence<>0 OR NOT EXISTS(SELECT 1 FROM workflow_dag_dependency_closures c WHERE c.workspace_id=NEW.workspace_id AND c.job_id=NEW.id)) THEN RAISE EXCEPTION 'WORKFLOW_DAG_DEPENDENCY_PROOF_REQUIRED'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_job_guard BEFORE UPDATE ON workflow_jobs FOR EACH ROW EXECUTE FUNCTION workflow_dag_job_guard();
CREATE FUNCTION workflow_dag_result_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT workflow_dag_job_eligible(NEW.workspace_id,NEW.job_id) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_result_guard BEFORE INSERT ON workflow_job_results FOR EACH ROW EXECUTE FUNCTION workflow_dag_result_guard();
CREATE FUNCTION workflow_dag_job_membership() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.job_key LIKE 'dag:%' AND NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n WHERE n.workspace_id=NEW.workspace_id AND n.job_id=NEW.id AND n.reused_result_id IS NULL AND NEW.job_key='dag:'||n.graph_id::text||':'||n.cycle::text||':'||n.node_key) THEN RAISE EXCEPTION 'WORKFLOW_DAG_NODE_IDENTITY'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_dag_job_membership AFTER INSERT ON workflow_jobs DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_dag_job_membership();

CREATE FUNCTION workflow_dag_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (SELECT current_cycle FROM workflow_dags WHERE workspace_id=OLD.workspace_id AND id=OLD.graph_id)<>OLD.cycle
 OR (OLD.state IN ('succeeded','failed','canceled','dependency_failed') AND NEW.state<>OLD.state) THEN RAISE EXCEPTION 'WORKFLOW_DAG_STALE_CYCLE'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_projection_guard BEFORE UPDATE ON workflow_dag_cycle_nodes FOR EACH ROW EXECUTE FUNCTION workflow_dag_projection_guard();
CREATE TRIGGER workflow_dag_node_projection_identity BEFORE UPDATE OR DELETE ON workflow_dag_cycle_nodes FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{state}');
CREATE TRIGGER workflow_dag_head_identity BEFORE UPDATE OR DELETE ON workflow_dags FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{current_cycle,revision}');
CREATE FUNCTION workflow_dag_head_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.current_cycle<>1 OR NEW.revision<>1 THEN RAISE EXCEPTION 'WORKFLOW_DAG_INITIAL_STATE'; END IF;
 ELSE
  IF NEW.revision<>OLD.revision+1 OR NEW.current_cycle<OLD.current_cycle OR NEW.current_cycle>OLD.current_cycle+1 THEN RAISE EXCEPTION 'WORKFLOW_DAG_STALE_CYCLE'; END IF;
  IF NEW.current_cycle<>OLD.current_cycle AND (NOT EXISTS(SELECT 1 FROM workflow_dag_recoveries r WHERE r.workspace_id=NEW.workspace_id AND r.graph_id=NEW.id AND r.source_cycle=OLD.current_cycle AND r.target_cycle=NEW.current_cycle) OR NOT EXISTS(SELECT 1 FROM workflow_dag_cycles c WHERE c.workspace_id=NEW.workspace_id AND c.graph_id=NEW.id AND c.cycle=OLD.current_cycle AND c.status IN ('failed','canceled'))) THEN RAISE EXCEPTION 'WORKFLOW_DAG_RECOVERY_REQUIRED'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_head_guard BEFORE INSERT OR UPDATE ON workflow_dags FOR EACH ROW EXECUTE FUNCTION workflow_dag_head_guard();
CREATE TRIGGER workflow_dag_cycle_identity BEFORE UPDATE OR DELETE ON workflow_dag_cycles FOR EACH ROW EXECUTE FUNCTION workflow_preserve_execution_identity('{status}');
CREATE FUNCTION workflow_dag_cycle_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.status<>'queued' THEN RAISE EXCEPTION 'WORKFLOW_DAG_INITIAL_STATE'; END IF;
 ELSE
  IF (OLD.status IN ('succeeded','failed','canceled') AND NEW.status<>OLD.status)
  OR (SELECT current_cycle FROM workflow_dags WHERE workspace_id=OLD.workspace_id AND id=OLD.graph_id)<>OLD.cycle THEN RAISE EXCEPTION 'WORKFLOW_DAG_STALE_CYCLE'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_cycle_guard BEFORE INSERT OR UPDATE ON workflow_dag_cycles FOR EACH ROW EXECUTE FUNCTION workflow_dag_cycle_guard();

CREATE FUNCTION workflow_dag_build_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE owner_tx bigint; owner_start timestamptz;
BEGIN
 IF TG_TABLE_NAME='workflow_dag_cycle_nodes' THEN
  SELECT build_txid,build_started_at INTO owner_tx,owner_start FROM workflow_dag_cycles WHERE workspace_id=NEW.workspace_id AND graph_id=NEW.graph_id AND cycle=NEW.cycle;
 ELSE
  SELECT build_txid,build_started_at INTO owner_tx,owner_start FROM workflow_dags WHERE workspace_id=NEW.workspace_id AND id=NEW.graph_id;
 END IF;
 IF owner_tx IS NULL OR owner_tx<>txid_current() OR owner_start IS DISTINCT FROM transaction_timestamp() THEN RAISE EXCEPTION 'WORKFLOW_DAG_SCOPE_SEALED'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_build_guard BEFORE INSERT ON workflow_dag_nodes FOR EACH ROW EXECUTE FUNCTION workflow_dag_build_guard();
CREATE TRIGGER workflow_dag_build_guard BEFORE INSERT ON workflow_dag_edges FOR EACH ROW EXECUTE FUNCTION workflow_dag_build_guard();
CREATE TRIGGER workflow_dag_build_guard BEFORE INSERT ON workflow_dag_cycle_nodes FOR EACH ROW EXECUTE FUNCTION workflow_dag_build_guard();

CREATE FUNCTION workflow_dag_publish_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE result workflow_job_results%ROWTYPE; job workflow_jobs%ROWTYPE; source_job uuid; source_result uuid;
BEGIN
 IF TG_TABLE_NAME='workflow_dags' THEN source_job:=NEW.root_job_id; source_result:=NEW.root_result_id;
 ELSE source_job:=NEW.job_id; source_result:=NEW.result_id; END IF;
 SELECT * INTO result FROM workflow_job_results WHERE workspace_id=NEW.workspace_id AND id=source_result AND job_id=source_job AND status='succeeded';
 SELECT * INTO job FROM workflow_jobs WHERE workspace_id=NEW.workspace_id AND id=source_job FOR UPDATE;
 IF result.id IS NULL OR job.id IS NULL OR job.status<>'running' OR job.fence<>result.fence OR job.lease_owner IS DISTINCT FROM result.owner_id OR job.lease_until IS DISTINCT FROM result.lease_until OR result.lease_until<=clock_timestamp() OR NOT workflow_dag_job_eligible(NEW.workspace_id,source_job) THEN RAISE EXCEPTION 'WORKFLOW_LEASE_LOST'; END IF;
 IF TG_TABLE_NAME='workflow_dags' AND job.kind NOT IN ('stage_start','storyboard_production') THEN RAISE EXCEPTION 'WORKFLOW_DAG_ANCHOR_INVALID'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_publish_guard BEFORE INSERT ON workflow_dags FOR EACH ROW EXECUTE FUNCTION workflow_dag_publish_guard();
CREATE TRIGGER workflow_dag_publish_guard BEFORE INSERT ON workflow_dag_checkpoints FOR EACH ROW EXECUTE FUNCTION workflow_dag_publish_guard();

CREATE FUNCTION workflow_dag_inbox_origin_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_outbox o ON o.workspace_id=n.workspace_id AND o.job_id=n.job_id AND o.run_id=n.run_id WHERE n.workspace_id=NEW.workspace_id AND n.graph_id=NEW.graph_id AND n.cycle=NEW.cycle AND n.job_id=NEW.job_id AND n.reused_result_id IS NULL AND o.id=NEW.event_id AND o.kind='job_result') THEN RAISE EXCEPTION 'WORKFLOW_DAG_EVENT_IDENTITY'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workflow_dag_inbox_origin_guard BEFORE INSERT ON workflow_dag_inbox FOR EACH ROW EXECUTE FUNCTION workflow_dag_inbox_origin_guard();
CREATE FUNCTION workflow_dag_closure_complete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_dag_cycle_nodes n JOIN workflow_jobs j ON j.workspace_id=n.workspace_id AND j.id=n.job_id WHERE n.workspace_id=NEW.workspace_id AND n.graph_id=NEW.graph_id AND n.cycle=NEW.cycle AND n.node_key=NEW.node_key AND n.state='dependency_failed' AND j.status=n.state AND j.fence=0) THEN RAISE EXCEPTION 'WORKFLOW_DAG_DEPENDENCY_PROOF_REQUIRED'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_dag_closure_complete AFTER INSERT ON workflow_dag_dependency_closures DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_dag_closure_complete();

-- Scope definitions and receipts are append-only; projections keep identity.
DO $$ DECLARE tab text; BEGIN
 FOREACH tab IN ARRAY ARRAY['workflow_dag_nodes','workflow_dag_edges','workflow_dag_checkpoints','workflow_dag_dependency_closures','workflow_dag_inbox','workflow_dag_outbox','workflow_dag_recoveries'] LOOP
  EXECUTE format('CREATE TRIGGER dag_fact_immutable BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact()',tab);
 END LOOP;
 FOREACH tab IN ARRAY ARRAY['workflow_dags','workflow_dag_nodes','workflow_dag_edges','workflow_dag_cycles','workflow_dag_cycle_nodes','workflow_dag_checkpoints','workflow_dag_dependency_closures','workflow_dag_inbox','workflow_dag_outbox','workflow_dag_recoveries'] LOOP
  EXECUTE format('CREATE TRIGGER dag_no_truncate BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact()',tab);
 END LOOP;
END $$;
