CREATE TABLE ops_tickets (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 task_id uuid,
 kind text NOT NULL CHECK (kind IN ('operations','quality')),
 title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
 next_step text NOT NULL CHECK (length(next_step) BETWEEN 1 AND 240),
 due_at timestamptz NOT NULL,
 owner_id uuid NOT NULL REFERENCES admin_users(id),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 action_key text NOT NULL CHECK (length(action_key) BETWEEN 1 AND 128),
 created_at timestamptz NOT NULL,
 UNIQUE (created_by,action_key),
 UNIQUE (id,workspace_id,task_id),
 FOREIGN KEY (workspace_id,task_id) REFERENCES creation_video_tasks(workspace_id,id)
);
CREATE INDEX ops_tickets_by_workspace ON ops_tickets(workspace_id,created_at DESC,id DESC);

CREATE TABLE ops_ticket_attributions (
 id uuid PRIMARY KEY,
 ticket_id uuid NOT NULL,
 workspace_id uuid NOT NULL,
 task_id uuid NOT NULL,
 failure_revision bigint NOT NULL CHECK (failure_revision>0),
 cause text NOT NULL CHECK (cause IN (
  'input_authorization','balance_budget','parameter_capability','rate_limit','provider_service','network_timeout',
  'content_review','media_processing','storage_persistence','internal_execution','user_canceled','unknown'
 )),
 evidence_ref text NOT NULL CHECK (length(evidence_ref) BETWEEN 1 AND 128),
 actor_id uuid NOT NULL REFERENCES admin_users(id),
 action_key text NOT NULL CHECK (length(action_key) BETWEEN 1 AND 128),
 recorded_at timestamptz NOT NULL,
 sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
 UNIQUE (ticket_id,actor_id,action_key),
 FOREIGN KEY (ticket_id,workspace_id,task_id) REFERENCES ops_tickets(id,workspace_id,task_id),
 FOREIGN KEY (workspace_id,task_id,failure_revision) REFERENCES creation_task_outcome_events(workspace_id,video_task_id,revision)
);
CREATE INDEX ops_ticket_attribution_by_failure ON ops_ticket_attributions(workspace_id,task_id,failure_revision,recorded_at DESC,sequence DESC);

CREATE FUNCTION ops_ticket_attribution_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM creation_task_outcome_events
  WHERE workspace_id=NEW.workspace_id AND video_task_id=NEW.task_id AND revision=NEW.failure_revision
    AND status='failed' AND recorded_at<=NEW.recorded_at
 ) THEN
  RAISE EXCEPTION 'OPS_TICKET_FAILURE_REQUIRED';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_ticket_attribution_source BEFORE INSERT ON ops_ticket_attributions
 FOR EACH ROW EXECUTE FUNCTION ops_ticket_attribution_guard();
CREATE TRIGGER ops_ticket_attribution_immutable BEFORE UPDATE OR DELETE ON ops_ticket_attributions
 FOR EACH ROW EXECUTE FUNCTION ops_task_input_immutable();
CREATE TRIGGER ops_ticket_attribution_no_truncate BEFORE TRUNCATE ON ops_ticket_attributions
 FOR EACH STATEMENT EXECUTE FUNCTION ops_task_input_immutable();

CREATE VIEW creation_ticket_failure_sources AS
SELECT workspace_id,video_task_id,revision,recorded_at FROM creation_task_outcome_events WHERE status='failed'
UNION ALL
SELECT workspace_id,video_task_id,revision,recorded_at FROM creation_task_outcome_events WHERE false;

CREATE VIEW creation_ticket_task_sources AS
SELECT workspace_id,id FROM creation_video_tasks WHERE kind IN ('single','variant')
UNION ALL
SELECT workspace_id,id FROM creation_video_tasks WHERE false;

CREATE VIEW ops_task_attribution_sources AS
SELECT workspace_id,task_id,failure_revision,cause,recorded_at,sequence FROM ops_ticket_attributions
UNION ALL
SELECT workspace_id,task_id,failure_revision,cause,recorded_at,sequence FROM ops_ticket_attributions WHERE false;
