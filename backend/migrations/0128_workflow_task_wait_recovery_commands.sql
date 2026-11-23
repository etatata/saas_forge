ALTER TABLE workflow_jobs DROP CONSTRAINT workflow_jobs_command_shape,
 ADD CONSTRAINT workflow_jobs_command_shape CHECK(
  (kind IN ('stage_start','wait_recovery') AND job_key='stage_start') OR
  (kind='storyboard_production' AND job_key ~ '^storyboard:[0-9a-f-]{36}$') OR
  (job_key ~ '^dag:[0-9a-f-]{36}:[1-9][0-9]*:[A-Za-z0-9][A-Za-z0-9_-]{0,63}$'
   AND kind ~ '^[a-z][a-z0-9_]{0,63}$' AND kind NOT IN ('stage_start','storyboard_production','wait_recovery')));
ALTER TABLE creation_task_execution_scopes DROP CONSTRAINT creation_task_execution_scopes_command_kind_check,
 ADD CONSTRAINT creation_task_execution_scopes_command_kind_check CHECK(command_kind IN ('stage_start','storyboard_production','wait_recovery'));

CREATE TABLE workflow_task_wait_recovery_commands (
 workspace_id uuid NOT NULL,
 expiry_event_id uuid NOT NULL REFERENCES creation_task_outcome_outbox(event_id),
 run_id uuid NOT NULL,
 root_job_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 action_digest text NOT NULL CHECK(action_digest ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(workspace_id,expiry_event_id), UNIQUE(workspace_id,actor_id,action_digest),
 UNIQUE(workspace_id,run_id), UNIQUE(workspace_id,root_job_id),
 FOREIGN KEY(workspace_id,run_id,root_job_id) REFERENCES workflow_jobs(workspace_id,run_id,id)
);

CREATE VIEW workflow_task_wait_recovery_inputs AS
 SELECT c.workspace_id,r.project_id,r.video_task_id,c.expiry_event_id,r.billing_unit_id,r.confirmation_id,
 c.run_id,c.root_job_id,c.actor_id,c.action_digest,r.created_at,u.scope AS quote_scope
 FROM workflow_task_wait_recovery_commands c
 JOIN workflow_runs r ON r.workspace_id=c.workspace_id AND r.id=c.run_id
 JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id AND u.confirmation_id=r.confirmation_id
 WHERE r.stage='wait_recovery' AND u.quote_status='confirmed' AND u.scope->>'kind'='marketing_wait_recovery';

CREATE FUNCTION workflow_task_wait_recovery_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM workflow_runs r
  JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.id=NEW.root_job_id
  JOIN billing_units u ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id AND u.confirmation_id=r.confirmation_id
  JOIN billing_reservations b ON b.workspace_id=u.workspace_id AND b.billing_unit_id=u.id AND b.kind='generation'
  JOIN creation_confirmations i ON i.workspace_id=r.workspace_id AND i.id=r.confirmation_id
  JOIN creation_task_outcome_events e ON e.workspace_id=r.workspace_id AND e.video_task_id=r.video_task_id AND e.id=NEW.expiry_event_id
  JOIN creation_task_execution_scopes old_scope ON old_scope.workspace_id=e.workspace_id AND old_scope.root_job_id=e.scope_id
  JOIN creation_task_execution_scopes new_scope ON new_scope.workspace_id=r.workspace_id AND new_scope.run_id=r.id AND new_scope.root_job_id=j.id
  JOIN creation_task_outcome_events next ON next.workspace_id=r.workspace_id AND next.video_task_id=r.video_task_id
   AND next.scope_id=j.id AND next.resume_expiry_event_id=e.id
  JOIN creation_task_outcome_outbox outgoing ON outgoing.event_id=next.id
  JOIN billing_task_wait_releases p ON p.workspace_id=e.workspace_id AND p.expiry_event_id=e.id
  JOIN billing_settlement_actions a ON a.workspace_id=p.workspace_id AND a.id=p.action_id
  WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.run_id AND r.funding_kind='quote'
   AND r.workflow_type='marketing_video' AND r.stage='wait_recovery' AND j.kind='wait_recovery' AND j.job_key='stage_start'
   AND i.video_task_id=r.video_task_id AND i.stage=r.stage
   AND b.status='open' AND b.amount=(u.quote_snapshot->>'maxCredits')::bigint AND u.quote_status='confirmed'
   AND u.scope->>'kind'='marketing_wait_recovery' AND u.scope->>'expiryEventId'=e.id::text AND u.scope->>'videoTaskId'=r.video_task_id::text
   AND u.scope->>'originalScopeId'=e.scope_id::text AND u.scope->>'originalCycle'=e.cycle::text AND u.scope->>'taskOutcomeRevision'=e.revision::text
   AND (u.quote_snapshot->>'projectRevision')::bigint=r.project_revision AND u.quote_snapshot->>'projectRef'=r.project_id::text
   AND p.action_id::text=u.scope->'remainder'->0->>'CloseActionID' AND p.line_key=u.scope->'demand'->>'lineKey'
   AND a.released>=b.amount
   AND e.wait_id IS NOT NULL AND e.status='user_not_continued' AND old_scope.run_id<>r.id
   AND new_scope.command_id=e.id AND new_scope.command_kind=j.kind AND new_scope.phase=old_scope.phase
   AND next.previous_status=e.status AND next.status='queued' AND next.cycle=0 AND next.revision=e.revision+1
   AND EXISTS(SELECT 1 FROM creation_task_events q WHERE q.workspace_id=r.workspace_id AND q.run_id=r.id
    AND q.kind='stage_queued' AND q.actor_id=NEW.actor_id)
 ) THEN RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_complete AFTER INSERT ON workflow_task_wait_recovery_commands
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_task_wait_recovery_complete();
CREATE TRIGGER task_wait_recovery_command_immutable BEFORE UPDATE OR DELETE ON workflow_task_wait_recovery_commands
 FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER task_wait_recovery_command_no_truncate BEFORE TRUNCATE ON workflow_task_wait_recovery_commands
 FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();

CREATE FUNCTION workflow_task_wait_recovery_run_required() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_commands c WHERE c.workspace_id=NEW.workspace_id AND c.run_id=NEW.id) THEN
  RAISE EXCEPTION 'WORKFLOW_TASK_WAIT_RECOVERY_COMMAND_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_run_required AFTER INSERT ON workflow_runs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.stage='wait_recovery') EXECUTE FUNCTION workflow_task_wait_recovery_run_required();

ALTER TABLE creation_task_outcome_events DROP CONSTRAINT task_outcome_wait_shape,
 ADD CONSTRAINT task_outcome_wait_shape CHECK(
  (scope_id IS NOT NULL OR wait_id IS NOT NULL OR resume_expiry_event_id IS NOT NULL) AND
  (wait_id IS NULL OR (status='user_not_continued' AND control_source_id IS NULL)) AND
  (resume_expiry_event_id IS NULL OR (cycle=0 AND wait_id IS NULL AND control_source_id IS NULL AND previous_status='user_not_continued'
   AND ((scope_id IS NULL AND status='awaiting_confirmation') OR (scope_id IS NOT NULL AND status='queued'))))
 );
DROP TRIGGER first_quote_wait_return_source ON creation_task_outcome_events;
CREATE TRIGGER first_quote_wait_return_source BEFORE INSERT ON creation_task_outcome_events FOR EACH ROW
 WHEN (NEW.resume_expiry_event_id IS NOT NULL AND NEW.scope_id IS NULL) EXECUTE FUNCTION creation_first_quote_wait_return_source();
DROP TRIGGER first_quote_wait_return_complete ON creation_task_outcome_events;
CREATE CONSTRAINT TRIGGER first_quote_wait_return_complete AFTER INSERT ON creation_task_outcome_events
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.resume_expiry_event_id IS NOT NULL AND NEW.scope_id IS NULL)
 EXECUTE FUNCTION creation_first_quote_wait_return_complete();

CREATE FUNCTION creation_scoped_wait_return_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(
  SELECT 1 FROM workflow_task_wait_recovery_commands c
  JOIN creation_task_execution_scopes s ON s.workspace_id=c.workspace_id AND s.run_id=c.run_id AND s.root_job_id=c.root_job_id
  JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.id=c.expiry_event_id
  JOIN creation_video_tasks t ON t.workspace_id=s.workspace_id AND t.id=s.video_task_id
  WHERE c.workspace_id=NEW.workspace_id AND c.expiry_event_id=NEW.resume_expiry_event_id AND c.root_job_id=NEW.scope_id
   AND s.video_task_id=NEW.video_task_id AND s.command_kind='wait_recovery' AND s.command_id=e.id
   AND e.video_task_id=NEW.video_task_id AND e.scope_id IS NOT NULL AND e.wait_id IS NOT NULL
   AND e.status=NEW.previous_status AND e.revision+1=NEW.revision
   AND t.execution_scope_id=NEW.scope_id AND t.execution_cycle=NEW.cycle AND t.outcome_revision=NEW.revision AND t.status=NEW.status
 ) THEN RAISE EXCEPTION 'CREATION_SCOPED_WAIT_RETURN_SOURCE_INVALID'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER scoped_wait_return_source BEFORE INSERT ON creation_task_outcome_events FOR EACH ROW
 WHEN (NEW.resume_expiry_event_id IS NOT NULL AND NEW.scope_id IS NOT NULL) EXECUTE FUNCTION creation_scoped_wait_return_source();

CREATE FUNCTION creation_scoped_wait_return_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status<>'queued' OR NEW.execution_cycle<>0 OR NOT EXISTS(
  SELECT 1 FROM workflow_task_wait_recovery_commands c JOIN creation_task_outcome_events e ON e.workspace_id=c.workspace_id AND e.id=c.expiry_event_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=c.workspace_id AND s.root_job_id=c.root_job_id AND s.run_id=c.run_id
  WHERE c.workspace_id=OLD.workspace_id AND e.video_task_id=OLD.id AND e.scope_id=OLD.execution_scope_id
   AND e.revision=OLD.outcome_revision AND e.cycle=OLD.execution_cycle AND e.status=OLD.status AND e.wait_id IS NOT NULL
   AND s.video_task_id=NEW.id AND s.root_job_id=NEW.execution_scope_id AND s.command_kind='wait_recovery' AND s.command_id=e.id
 ) THEN RAISE EXCEPTION 'CREATION_SCOPED_WAIT_RETURN_UNAUTHORIZED'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER scoped_wait_return_guard BEFORE UPDATE ON creation_video_tasks FOR EACH ROW
 WHEN (OLD.status='user_not_continued' AND OLD.execution_scope_id IS NOT NULL AND NEW.status IS DISTINCT FROM OLD.status)
 EXECUTE FUNCTION creation_scoped_wait_return_guard();

CREATE FUNCTION billing_has_task_wait_recovery(wid uuid, unit uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM workflow_task_wait_recovery_commands c JOIN workflow_runs r ON r.workspace_id=c.workspace_id AND r.id=c.run_id
 WHERE r.workspace_id=wid AND r.billing_unit_id=unit AND r.stage='wait_recovery');
$$;
CREATE OR REPLACE FUNCTION billing_recovery_draft_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM billing_units u WHERE u.workspace_id=NEW.workspace_id AND u.id=NEW.billing_unit_id AND u.scope->>'kind'='marketing_wait_recovery')
    AND NOT billing_has_task_wait_recovery(NEW.workspace_id,NEW.billing_unit_id) THEN
  RAISE EXCEPTION 'BILLING_RECOVERY_EXECUTION_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
DROP TRIGGER task_wait_recovery_reservation ON billing_reservations;
CREATE CONSTRAINT TRIGGER task_wait_recovery_reservation AFTER INSERT ON billing_reservations
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_recovery_draft_reservation_guard();

CREATE FUNCTION billing_task_wait_recovery_quote_confirm_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT billing_has_task_wait_recovery(NEW.workspace_id,NEW.id) THEN
  RAISE EXCEPTION 'BILLING_RECOVERY_EXECUTION_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_wait_recovery_quote_confirm_guard AFTER INSERT OR UPDATE ON billing_units
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.quote_status='confirmed' AND NEW.scope->>'kind'='marketing_wait_recovery')
 EXECUTE FUNCTION billing_task_wait_recovery_quote_confirm_guard();

-- Lines still protected by the expired source remain eligible for later
-- checks after a separate funded command advances the current task scope.
CREATE OR REPLACE VIEW billing_task_wait_release_sources AS
 SELECT e.workspace_id,e.video_task_id,t.project_id,e.id AS expiry_event_id,o.occurred_at,b.id AS budget_id,b.base_unit_id
 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id
 JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
 JOIN workflow_runs r ON r.workspace_id=s.workspace_id AND r.id=s.run_id
 JOIN billing_marketing_budgets b ON b.workspace_id=e.workspace_id AND b.video_task_id=e.video_task_id AND b.base_unit_id=r.billing_unit_id
 WHERE e.wait_id IS NOT NULL AND e.status='user_not_continued' AND (
  (t.outcome_revision=e.revision AND t.status=e.status AND t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle)
  OR EXISTS(SELECT 1 FROM creation_task_outcome_events resumed JOIN creation_task_outcome_outbox receipt ON receipt.event_id=resumed.id
   WHERE resumed.workspace_id=e.workspace_id AND resumed.video_task_id=e.video_task_id AND resumed.resume_expiry_event_id=e.id
    AND resumed.scope_id IS NOT NULL AND resumed.status='queued')
 );
