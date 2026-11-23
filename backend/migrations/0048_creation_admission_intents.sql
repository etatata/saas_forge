-- Accepted sending actions are separate from drafts, quotes and execution runs.
-- Foundation 0001 already owns creation_requests. Preserve those metadata-only
-- rows as version 0; do not invent an actor, input, skill or task for them.
ALTER TABLE creation_requests
 ADD COLUMN admission_version integer NOT NULL DEFAULT 0 CHECK(admission_version IN (0,1)),
 ADD COLUMN created_by uuid REFERENCES merchant_users(id),
 ADD COLUMN business_key text CHECK(char_length(business_key) BETWEEN 1 AND 128),
 ADD COLUMN kind text CHECK(kind IN ('single','batch')),
 ADD COLUMN draft_id text CHECK(draft_id ~ '^[A-Za-z0-9_-]{1,128}$'),
 ADD COLUMN draft_revision bigint CHECK(draft_revision>0),
 ADD COLUMN project_revision bigint CHECK(project_revision>=0),
 ADD COLUMN skill_id uuid,
 ADD COLUMN skill_version_id uuid,
 ADD COLUMN skill_version_state text CHECK(skill_version_state='published'),
 ADD COLUMN workflow_type text CHECK(workflow_type ~ '^[a-z][a-z0-9_]{0,63}$'),
 ADD CONSTRAINT creation_request_admission_shape CHECK(
  (admission_version=0 AND created_by IS NULL AND business_key IS NULL AND kind IS NULL AND draft_id IS NULL AND draft_revision IS NULL AND project_revision IS NULL AND skill_id IS NULL AND skill_version_id IS NULL AND skill_version_state IS NULL AND workflow_type IS NULL)
  OR (admission_version=1 AND created_by IS NOT NULL AND business_key IS NOT NULL AND kind IS NOT NULL AND draft_id IS NOT NULL AND draft_revision IS NOT NULL AND project_revision IS NOT NULL AND skill_id IS NOT NULL AND skill_version_id IS NOT NULL AND skill_version_state IS NOT NULL AND skill_version_state='published' AND workflow_type IS NOT NULL)
 ),
 ADD CONSTRAINT creation_request_kind_id UNIQUE(workspace_id,id,kind),
 ADD CONSTRAINT creation_request_actor_id UNIQUE(workspace_id,id,created_by),
 ADD CONSTRAINT creation_request_project_id UNIQUE(workspace_id,id,project_id),
 ADD CONSTRAINT creation_request_action UNIQUE(workspace_id,created_by,business_key),
 ADD CONSTRAINT creation_request_skill_fk FOREIGN KEY(skill_id,skill_version_id,skill_version_state) REFERENCES platform_skill_versions(skill_id,id,state);
CREATE TABLE creation_request_bodies (
 workspace_id uuid NOT NULL,
 request_id uuid NOT NULL,
 created_by uuid NOT NULL,
 body_ciphertext bytea NOT NULL CHECK(octet_length(body_ciphertext)>=28),
 PRIMARY KEY(workspace_id,request_id),
 FOREIGN KEY(workspace_id,request_id,created_by) REFERENCES creation_requests(workspace_id,id,created_by)
);
CREATE TABLE creation_video_tasks (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 request_id uuid NOT NULL,
 request_kind text NOT NULL,
 kind text NOT NULL CHECK(kind IN ('single','batch_parent','variant')),
 variant_key text NOT NULL,
 parent_task_id uuid,
 parent_kind text NOT NULL DEFAULT 'batch_parent' CHECK(parent_kind='batch_parent'),
 status text NOT NULL DEFAULT 'awaiting_confirmation' CHECK(status IN ('awaiting_input','awaiting_confirmation','queued','running','succeeded','failed','canceled','user_not_continued')),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,project_id,id),
 UNIQUE(workspace_id,request_id,id,kind),
 UNIQUE(workspace_id,request_id,variant_key),
 CHECK((request_kind='single' AND kind='single' AND variant_key='single' AND parent_task_id IS NULL)
    OR (request_kind='batch' AND kind='batch_parent' AND variant_key='' AND parent_task_id IS NULL)
    OR (request_kind='batch' AND kind='variant' AND char_length(variant_key) BETWEEN 1 AND 128 AND parent_task_id IS NOT NULL)),
 FOREIGN KEY(workspace_id,request_id,request_kind) REFERENCES creation_requests(workspace_id,id,kind),
 FOREIGN KEY(workspace_id,request_id,project_id) REFERENCES creation_requests(workspace_id,id,project_id),
 FOREIGN KEY(workspace_id,request_id,parent_task_id,parent_kind) REFERENCES creation_video_tasks(workspace_id,request_id,id,kind)
);
CREATE INDEX creation_tasks_workspace_created ON creation_video_tasks(workspace_id,created_at,id);
CREATE INDEX creation_tasks_project_created ON creation_video_tasks(workspace_id,project_id,created_at,id);
CREATE TABLE creation_task_events (
 sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 id uuid NOT NULL UNIQUE,
 workspace_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 kind text NOT NULL,
 reason_code text,
 occurred_at timestamptz NOT NULL,
 recorded_at timestamptz NOT NULL,
 details jsonb NOT NULL DEFAULT '{}'::jsonb CHECK(jsonb_typeof(details)='object'),
 FOREIGN KEY(workspace_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,id)
);
CREATE INDEX creation_task_events_task_sequence ON creation_task_events(workspace_id,video_task_id,sequence);

-- A stable pending stage intent survives ordinary requoting. An explicit next
-- intent or project revision changes the current pointer, never an old snapshot.
CREATE TABLE creation_confirmations (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 stage text NOT NULL CHECK(stage ~ '^[a-z][a-z0-9_]{0,31}$'),
 ordinal bigint NOT NULL CHECK(ordinal>0),
 project_revision bigint NOT NULL CHECK(project_revision>=0),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 superseded_at timestamptz,
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,video_task_id,stage,id),
 UNIQUE(workspace_id,video_task_id,stage,ordinal),
 FOREIGN KEY(workspace_id,project_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,project_id,id)
);
CREATE TABLE creation_stages (
 workspace_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 stage text NOT NULL CHECK(stage ~ '^[a-z][a-z0-9_]{0,31}$'),
 ordinal bigint NOT NULL DEFAULT 0 CHECK(ordinal>=0),
 current_confirmation_id uuid,
 PRIMARY KEY(workspace_id,video_task_id,stage),
 FOREIGN KEY(workspace_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,id),
 FOREIGN KEY(workspace_id,video_task_id,stage,current_confirmation_id) REFERENCES creation_confirmations(workspace_id,video_task_id,stage,id)
);
CREATE TABLE creation_confirmation_actions (
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 business_key text NOT NULL CHECK(char_length(business_key) BETWEEN 1 AND 128),
 video_task_id uuid NOT NULL,
 stage text NOT NULL,
 confirmation_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,actor_id,business_key),
 FOREIGN KEY(workspace_id,video_task_id,stage,confirmation_id) REFERENCES creation_confirmations(workspace_id,video_task_id,stage,id)
);
CREATE FUNCTION creation_immutable_fact() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'CREATION_IMMUTABLE_FACT';
END $$;
CREATE TRIGGER creation_requests_immutable BEFORE UPDATE OR DELETE ON creation_requests FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_confirmation_actions_immutable BEFORE UPDATE OR DELETE ON creation_confirmation_actions FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_task_events_immutable BEFORE UPDATE OR DELETE ON creation_task_events FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE FUNCTION creation_preserve_task_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(OLD)-ARRAY['status','updated_at']) IS DISTINCT FROM (to_jsonb(NEW)-ARRAY['status','updated_at']) THEN
  RAISE EXCEPTION 'CREATION_TASK_IDENTITY_IMMUTABLE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_task_identity BEFORE UPDATE ON creation_video_tasks FOR EACH ROW EXECUTE FUNCTION creation_preserve_task_identity();
CREATE FUNCTION creation_preserve_confirmation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF (to_jsonb(OLD)-'superseded_at') IS DISTINCT FROM (to_jsonb(NEW)-'superseded_at')
 OR (OLD.superseded_at IS NOT NULL AND OLD.superseded_at IS DISTINCT FROM NEW.superseded_at) THEN
  RAISE EXCEPTION 'CREATION_CONFIRMATION_IMMUTABLE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_confirmation_snapshot BEFORE UPDATE ON creation_confirmations FOR EACH ROW EXECUTE FUNCTION creation_preserve_confirmation();
CREATE TRIGGER creation_confirmation_no_delete BEFORE DELETE ON creation_confirmations FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();

-- Published input policy and stored workflow identity must name the same fact.
ALTER TABLE platform_skill_versions ADD CONSTRAINT platform_skill_version_workflow_identity UNIQUE(id,workflow);
ALTER TABLE creation_requests ADD CONSTRAINT creation_request_workflow_fk FOREIGN KEY(skill_version_id,workflow_type) REFERENCES platform_skill_versions(id,workflow);

CREATE UNIQUE INDEX creation_task_admitted_once ON creation_task_events(workspace_id,video_task_id,kind) WHERE kind='admitted';
CREATE FUNCTION creation_check_admission() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.admission_version=1 AND (
  NOT EXISTS(SELECT 1 FROM creation_request_bodies WHERE workspace_id=NEW.workspace_id AND request_id=NEW.id)
  OR (SELECT count(*) FROM creation_video_tasks WHERE workspace_id=NEW.workspace_id AND request_id=NEW.id AND parent_task_id IS NULL)<>1
 ) THEN RAISE EXCEPTION 'CREATION_ADMISSION_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_request_complete AFTER INSERT ON creation_requests DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_check_admission();
CREATE FUNCTION creation_check_task_admitted_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_task_events WHERE workspace_id=NEW.workspace_id AND video_task_id=NEW.id AND kind='admitted') THEN
  RAISE EXCEPTION 'CREATION_ADMISSION_EVENT_REQUIRED';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_task_admitted_event AFTER INSERT ON creation_video_tasks DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_check_task_admitted_event();
CREATE TRIGGER creation_request_body_snapshot BEFORE UPDATE ON creation_request_bodies FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_requests_no_truncate BEFORE TRUNCATE ON creation_requests FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_tasks_no_truncate BEFORE TRUNCATE ON creation_video_tasks FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_events_no_truncate BEFORE TRUNCATE ON creation_task_events FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_confirmations_no_truncate BEFORE TRUNCATE ON creation_confirmations FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_actions_no_truncate BEFORE TRUNCATE ON creation_confirmation_actions FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
