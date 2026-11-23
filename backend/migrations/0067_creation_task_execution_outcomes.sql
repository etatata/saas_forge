-- Execution authority is registered only for newly confirmed commands. Old
-- tasks/runs and their statuses are retained without a guessed scope backfill.
CREATE TABLE creation_task_execution_scopes (
 workspace_id uuid NOT NULL, root_job_id uuid NOT NULL,
 video_task_id uuid NOT NULL, project_id uuid NOT NULL, request_id uuid NOT NULL,
 run_id uuid NOT NULL, command_kind text NOT NULL CHECK(command_kind IN ('stage_start','storyboard_production')),
 command_id uuid NOT NULL, phase text NOT NULL CHECK(phase IN ('preview','production')),
 sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE, created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,root_job_id), UNIQUE(workspace_id,video_task_id,root_job_id),
 FOREIGN KEY(workspace_id,project_id,request_id,video_task_id,run_id)
 REFERENCES workflow_runs(workspace_id,project_id,request_id,video_task_id,id),
 FOREIGN KEY(workspace_id,run_id,root_job_id,command_kind)
 REFERENCES workflow_jobs(workspace_id,run_id,id,kind)
);
ALTER TABLE creation_video_tasks ADD COLUMN execution_scope_id uuid,
 ADD COLUMN execution_cycle bigint NOT NULL DEFAULT 0 CHECK(execution_cycle>=0),
 ADD COLUMN outcome_revision bigint NOT NULL DEFAULT 0 CHECK(outcome_revision>=0),
 ADD CONSTRAINT creation_current_execution_scope FOREIGN KEY(workspace_id,id,execution_scope_id)
 REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id);
CREATE OR REPLACE FUNCTION creation_preserve_task_identity() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF (to_jsonb(OLD)-ARRAY['status','updated_at','execution_scope_id','execution_cycle','outcome_revision']) IS DISTINCT FROM
    (to_jsonb(NEW)-ARRAY['status','updated_at','execution_scope_id','execution_cycle','outcome_revision']) THEN
  RAISE EXCEPTION 'CREATION_TASK_IDENTITY_IMMUTABLE';
 END IF;
 RETURN NEW;
END$$;
CREATE TABLE creation_task_outcome_events (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL, video_task_id uuid NOT NULL,
 scope_id uuid NOT NULL, cycle bigint NOT NULL CHECK(cycle>=0), revision bigint NOT NULL CHECK(revision>0),
 previous_status text NOT NULL, status text NOT NULL CHECK(status IN ('awaiting_input','queued','running','awaiting_confirmation','succeeded','failed','canceled','user_not_continued')),
 recorded_at timestamptz NOT NULL,
 UNIQUE(workspace_id,video_task_id,revision),
 FOREIGN KEY(workspace_id,video_task_id,scope_id)
 REFERENCES creation_task_execution_scopes(workspace_id,video_task_id,root_job_id)
);
CREATE TABLE creation_task_outcome_outbox (
 event_id uuid PRIMARY KEY REFERENCES creation_task_outcome_events(id),
 occurred_at timestamptz NOT NULL
);
CREATE TABLE creation_task_outcome_inbox (
 workspace_id uuid NOT NULL, source_kind text NOT NULL CHECK(source_kind IN ('job_result','dag_changed','technical')),
 source_id uuid NOT NULL, video_task_id uuid NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('applied','stale')), recorded_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,source_kind,source_id),
 FOREIGN KEY(workspace_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,id)
);
-- The live final composition publisher explicitly selects the final work.
-- Neither latest ordinal nor an arbitrary successful compose node is finality.
CREATE TABLE creation_task_final_outputs (
 workspace_id uuid NOT NULL, scope_id uuid NOT NULL,
 work_version_id uuid NOT NULL, result_id uuid NOT NULL, cycle bigint NOT NULL CHECK(cycle>0),
 PRIMARY KEY(workspace_id,scope_id,cycle),
 FOREIGN KEY(workspace_id,scope_id) REFERENCES creation_task_execution_scopes(workspace_id,root_job_id),
 FOREIGN KEY(workspace_id,work_version_id) REFERENCES work_version_outputs(workspace_id,work_version_id),
 FOREIGN KEY(workspace_id,result_id) REFERENCES workflow_job_results(workspace_id,id)
);
CREATE FUNCTION creation_final_output_source() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_execution_scopes s
  JOIN workflow_dags g ON g.workspace_id=s.workspace_id AND g.root_job_id=s.root_job_id
  JOIN work_versions v ON v.workspace_id=g.workspace_id AND v.graph_id=g.id AND v.run_id=s.run_id AND v.video_task_id=s.video_task_id
  JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
  JOIN workflow_dag_cycles c ON c.workspace_id=g.workspace_id AND c.graph_id=g.id AND c.cycle=NEW.cycle
  WHERE s.workspace_id=NEW.workspace_id AND s.root_job_id=NEW.scope_id AND s.phase='production'
   AND v.id=NEW.work_version_id AND o.result_id=NEW.result_id AND NEW.cycle=g.current_cycle) THEN
  RAISE EXCEPTION 'TASK_FINAL_OUTPUT_SOURCE_CONFLICT';
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER task_final_output_source BEFORE INSERT ON creation_task_final_outputs FOR EACH ROW EXECUTE FUNCTION creation_final_output_source();
CREATE FUNCTION creation_execution_projection_guard() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 old_seq bigint; new_seq bigint;
BEGIN
 IF (NEW.execution_scope_id,NEW.execution_cycle,NEW.outcome_revision) IS DISTINCT FROM
    (OLD.execution_scope_id,OLD.execution_cycle,OLD.outcome_revision)
    OR (OLD.execution_scope_id IS NOT NULL AND NEW.status IS DISTINCT FROM OLD.status) THEN
  IF NEW.outcome_revision<>OLD.outcome_revision+1 OR NEW.execution_scope_id IS NULL THEN
   RAISE EXCEPTION 'TASK_OUTCOME_REVISION_CONFLICT';
  END IF;
  IF NEW.execution_scope_id=OLD.execution_scope_id AND NEW.execution_cycle<OLD.execution_cycle THEN
   RAISE EXCEPTION 'TASK_OUTCOME_CYCLE_CONFLICT';
  END IF;
  IF NEW.execution_scope_id IS DISTINCT FROM OLD.execution_scope_id AND OLD.execution_scope_id IS NOT NULL THEN
   SELECT sequence INTO old_seq FROM creation_task_execution_scopes WHERE workspace_id=OLD.workspace_id AND root_job_id=OLD.execution_scope_id;
   SELECT sequence INTO new_seq FROM creation_task_execution_scopes WHERE workspace_id=NEW.workspace_id AND root_job_id=NEW.execution_scope_id;
   IF new_seq<=old_seq THEN RAISE EXCEPTION 'TASK_OUTCOME_SCOPE_CONFLICT'; END IF;
  END IF;
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER task_outcome_projection BEFORE UPDATE ON creation_video_tasks FOR EACH ROW EXECUTE FUNCTION creation_execution_projection_guard();
CREATE FUNCTION creation_execution_complete() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF TG_TABLE_NAME='creation_video_tasks' THEN
  IF NEW.outcome_revision>0 AND NOT EXISTS(SELECT 1 FROM creation_task_outcome_events e
   WHERE e.workspace_id=NEW.workspace_id AND e.video_task_id=NEW.id AND e.revision=NEW.outcome_revision
   AND e.scope_id=NEW.execution_scope_id AND e.cycle=NEW.execution_cycle AND e.status=NEW.status) THEN
   RAISE EXCEPTION 'TASK_OUTCOME_EVENT_MISSING';
  END IF;
 ELSE
  IF NOT EXISTS(SELECT 1 FROM creation_task_outcome_outbox o WHERE o.event_id=NEW.id) THEN
   RAISE EXCEPTION 'TASK_OUTCOME_OUTBOX_MISSING';
  END IF;
 END IF;
 RETURN NULL;
END$$;
-- Only changed outcome projections require a matching transition, preserving
-- historical callers that update pre-existing status-only facts.
CREATE CONSTRAINT TRIGGER task_outcome_complete AFTER UPDATE ON creation_video_tasks
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 WHEN (OLD.outcome_revision IS DISTINCT FROM NEW.outcome_revision) EXECUTE FUNCTION creation_execution_complete();
CREATE CONSTRAINT TRIGGER task_outcome_event_complete AFTER INSERT ON creation_task_outcome_events
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_execution_complete();
CREATE INDEX creation_task_execution_sweep ON creation_video_tasks(workspace_id,id) WHERE execution_scope_id IS NOT NULL;
CREATE FUNCTION creation_preserve_execution_fact() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 RAISE EXCEPTION 'TASK_EXECUTION_FACT_IMMUTABLE';
END$$;
DO $$DECLARE t text; BEGIN
 FOREACH t IN ARRAY ARRAY['creation_task_execution_scopes','creation_task_outcome_events','creation_task_outcome_outbox','creation_task_outcome_inbox','creation_task_final_outputs'] LOOP
 EXECUTE format('CREATE TRIGGER immutable_fact BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact()',t);
 EXECUTE format('CREATE TRIGGER immutable_history BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact()',t);
 END LOOP;
END$$;
