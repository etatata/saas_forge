ALTER TABLE creation_confirmations ADD CONSTRAINT creation_confirmation_task_identity UNIQUE(workspace_id,video_task_id,id);
ALTER TABLE billing_units ADD CONSTRAINT billing_unit_confirmation_event_identity UNIQUE(workspace_id,id,confirmation_id);
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_run_task_confirmation_identity UNIQUE(workspace_id,id,video_task_id,confirmation_id,billing_unit_id);
ALTER TABLE creation_task_events
 ADD COLUMN confirmation_id uuid,
 ADD COLUMN billing_unit_id uuid,
 ADD COLUMN run_id uuid,
 ADD COLUMN actor_id uuid REFERENCES merchant_users(id),
 ADD COLUMN action_digest text CHECK(action_digest ~ '^[0-9a-f]{64}$'),
 ADD CONSTRAINT creation_event_confirmation_fk FOREIGN KEY(workspace_id,video_task_id,confirmation_id) REFERENCES creation_confirmations(workspace_id,video_task_id,id),
 ADD CONSTRAINT creation_event_billing_fk FOREIGN KEY(workspace_id,billing_unit_id,confirmation_id) REFERENCES billing_units(workspace_id,id,confirmation_id),
 ADD CONSTRAINT creation_event_run_fk FOREIGN KEY(workspace_id,run_id,video_task_id,confirmation_id,billing_unit_id) REFERENCES workflow_runs(workspace_id,id,video_task_id,confirmation_id,billing_unit_id),
 ADD CONSTRAINT creation_confirmation_outcome_shape CHECK(
  (kind='stage_queued' AND confirmation_id IS NOT NULL AND billing_unit_id IS NOT NULL AND run_id IS NOT NULL AND actor_id IS NOT NULL AND reason_code IS NULL AND action_digest IS NULL)
  OR (kind='confirmation_rejected' AND confirmation_id IS NOT NULL AND billing_unit_id IS NOT NULL AND run_id IS NULL AND actor_id IS NOT NULL AND action_digest IS NOT NULL AND reason_code IS NOT NULL)
  OR (kind NOT IN ('stage_queued','confirmation_rejected') AND confirmation_id IS NULL AND billing_unit_id IS NULL AND run_id IS NULL AND actor_id IS NULL AND action_digest IS NULL)
 );
CREATE UNIQUE INDEX creation_queued_confirmation_once ON creation_task_events(workspace_id,confirmation_id) WHERE kind='stage_queued';
CREATE UNIQUE INDEX creation_rejected_action_once ON creation_task_events(workspace_id,confirmation_id,billing_unit_id,actor_id,action_digest,reason_code) WHERE kind='confirmation_rejected';
CREATE FUNCTION creation_require_run_queued_outcome() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_events WHERE workspace_id=NEW.workspace_id AND run_id=NEW.id AND kind='stage_queued') THEN
  RAISE EXCEPTION 'CREATION_QUEUED_OUTCOME_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_z_creation_queued_outcome AFTER INSERT ON workflow_runs
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_require_run_queued_outcome();
