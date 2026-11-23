-- Explicit variant-list confirmation freezes task identities, without billing.
ALTER TABLE creation_video_tasks ADD CONSTRAINT creation_variant_task_identity
 UNIQUE(workspace_id,id,request_id,parent_task_id,variant_key,kind);
CREATE TABLE creation_variant_sets (
 workspace_id uuid NOT NULL,
 confirmation_id uuid PRIMARY KEY,
 project_id uuid NOT NULL,
 project_revision bigint NOT NULL,
 request_id uuid NOT NULL,
 parent_task_id uuid NOT NULL,
 parent_kind text NOT NULL DEFAULT 'batch_parent' CHECK(parent_kind='batch_parent'),
 stage text NOT NULL DEFAULT 'variants' CHECK(stage='variants'),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 variant_count integer NOT NULL CONSTRAINT creation_variant_set_count_check CHECK(variant_count BETWEEN 1 AND 1000),
 UNIQUE(workspace_id,confirmation_id),
 UNIQUE(workspace_id,parent_task_id,confirmation_id),
 UNIQUE(workspace_id,confirmation_id,request_id,parent_task_id),
 CONSTRAINT creation_variant_set_confirmation_fk FOREIGN KEY(workspace_id,confirmation_id,project_id,parent_task_id,stage,project_revision)
 REFERENCES creation_confirmations(workspace_id,id,project_id,video_task_id,stage,project_revision),
 CONSTRAINT creation_variant_set_parent_fk FOREIGN KEY(workspace_id,request_id,parent_task_id,parent_kind)
 REFERENCES creation_video_tasks(workspace_id,request_id,id,kind)
);
CREATE TABLE creation_variant_members (
 workspace_id uuid NOT NULL,
 confirmation_id uuid NOT NULL,
 request_id uuid NOT NULL,
 parent_task_id uuid NOT NULL,
 variant_key text NOT NULL CHECK(variant_key ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$'),
 video_task_id uuid NOT NULL,
 task_kind text NOT NULL DEFAULT 'variant' CHECK(task_kind='variant'),
 PRIMARY KEY(workspace_id,confirmation_id,variant_key),
 UNIQUE(workspace_id,confirmation_id,video_task_id),
 CONSTRAINT creation_variant_member_set_fk FOREIGN KEY(workspace_id,confirmation_id,request_id,parent_task_id)
 REFERENCES creation_variant_sets(workspace_id,confirmation_id,request_id,parent_task_id),
 CONSTRAINT creation_variant_member_task_fk FOREIGN KEY(workspace_id,video_task_id,request_id,parent_task_id,variant_key,task_kind)
 REFERENCES creation_video_tasks(workspace_id,id,request_id,parent_task_id,variant_key,kind)
);
CREATE TABLE creation_variant_actions (
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 business_key text NOT NULL CHECK(char_length(business_key) BETWEEN 1 AND 128),
 confirmation_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,actor_id,business_key),
 CONSTRAINT creation_variant_action_set_fk FOREIGN KEY(workspace_id,confirmation_id) REFERENCES creation_variant_sets(workspace_id,confirmation_id)
);
ALTER TABLE creation_task_events ADD COLUMN variant_confirmation_id uuid,
 ADD CONSTRAINT creation_variant_event_shape CHECK((kind='variants_confirmed')=(variant_confirmation_id IS NOT NULL)),
 ADD CONSTRAINT creation_variant_event_identity FOREIGN KEY(workspace_id,video_task_id,variant_confirmation_id)
 REFERENCES creation_variant_sets(workspace_id,parent_task_id,confirmation_id);
CREATE UNIQUE INDEX creation_variant_confirmed_event_once ON creation_task_events(workspace_id,variant_confirmation_id) WHERE kind='variants_confirmed';
CREATE FUNCTION creation_variant_set_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE confirmed creation_variant_sets%ROWTYPE;
BEGIN
 SELECT * INTO STRICT confirmed FROM creation_variant_sets WHERE workspace_id=NEW.workspace_id AND confirmation_id=NEW.confirmation_id;
 IF (SELECT count(*) FROM creation_variant_members WHERE workspace_id=confirmed.workspace_id AND confirmation_id=confirmed.confirmation_id)<>confirmed.variant_count
 OR NOT EXISTS(SELECT 1 FROM creation_task_events WHERE workspace_id=confirmed.workspace_id AND video_task_id=confirmed.parent_task_id AND variant_confirmation_id=confirmed.confirmation_id AND kind='variants_confirmed')
 OR NOT EXISTS(SELECT 1 FROM creation_variant_actions WHERE workspace_id=confirmed.workspace_id AND confirmation_id=confirmed.confirmation_id AND actor_id=confirmed.created_by) THEN
  RAISE EXCEPTION 'CREATION_VARIANT_SET_INCOMPLETE';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_variant_set_complete AFTER INSERT ON creation_variant_sets
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_variant_set_complete();
CREATE CONSTRAINT TRIGGER creation_variant_members_complete AFTER INSERT ON creation_variant_members
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_variant_set_complete();
CREATE TRIGGER creation_variant_sets_immutable BEFORE UPDATE OR DELETE ON creation_variant_sets FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_variant_members_immutable BEFORE UPDATE OR DELETE ON creation_variant_members FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_variant_actions_immutable BEFORE UPDATE OR DELETE ON creation_variant_actions FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_variant_sets_no_truncate BEFORE TRUNCATE ON creation_variant_sets FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_variant_members_no_truncate BEFORE TRUNCATE ON creation_variant_members FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_variant_actions_no_truncate BEFORE TRUNCATE ON creation_variant_actions FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
