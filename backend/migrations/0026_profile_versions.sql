ALTER TABLE asset_profiles ADD COLUMN current_revision bigint NOT NULL DEFAULT 0 CHECK(current_revision>=0);
UPDATE asset_profiles p SET current_revision=COALESCE((SELECT max(revision) FROM asset_profile_versions v WHERE v.profile_id=p.id),0);
ALTER TABLE asset_profile_versions ADD COLUMN schema_version integer NOT NULL DEFAULT 1 CHECK(schema_version IN (1,2));
ALTER TABLE asset_profile_versions ADD CONSTRAINT asset_profile_version_owner_unique UNIQUE(workspace_id,profile_id,id);
CREATE TABLE asset_profile_files (
 workspace_id uuid NOT NULL,
 profile_version_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('image','photo','logo','light_logo','dark_logo')),
 position integer NOT NULL CHECK(position>=0),
 PRIMARY KEY(profile_version_id,position),
 UNIQUE(profile_version_id,file_version_id,role),
 FOREIGN KEY(workspace_id,profile_version_id) REFERENCES asset_profile_versions(workspace_id,id),
 FOREIGN KEY(workspace_id,file_version_id) REFERENCES file_versions(workspace_id,id)
);
ALTER TABLE asset_project_snapshots ADD COLUMN project_id uuid;
ALTER TABLE asset_project_snapshots ADD COLUMN project_revision bigint;
ALTER TABLE asset_project_snapshots ADD COLUMN data_snapshot jsonb;
UPDATE asset_project_snapshots s SET data_snapshot=v.data FROM asset_profile_versions v WHERE v.id=s.profile_version_id;
ALTER TABLE asset_project_snapshots ALTER COLUMN data_snapshot SET NOT NULL;
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint x WHERE conrelid='asset_project_snapshots'::regclass AND contype='u' AND EXISTS(SELECT 1 FROM unnest(x.conkey) a JOIN pg_attribute p ON p.attrelid=x.conrelid AND p.attnum=a WHERE p.attname='project_ref') LOOP
 EXECUTE format('ALTER TABLE asset_project_snapshots DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
ALTER TABLE asset_project_snapshots ADD CONSTRAINT profile_snapshot_identity UNIQUE(workspace_id,id);
ALTER TABLE asset_project_snapshots ADD CONSTRAINT profile_snapshot_selection UNIQUE(workspace_id,project_id,profile_id,id);
ALTER TABLE asset_project_snapshots ADD CONSTRAINT profile_snapshot_project_revision UNIQUE(workspace_id,project_id,profile_id,project_revision);
ALTER TABLE asset_project_snapshots ADD FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id);
ALTER TABLE asset_project_snapshots ADD FOREIGN KEY(workspace_id,profile_id,profile_version_id) REFERENCES asset_profile_versions(workspace_id,profile_id,id);
CREATE TABLE asset_project_selections (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 profile_id uuid NOT NULL,
 snapshot_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,project_id,profile_id),
 FOREIGN KEY(workspace_id,project_id,profile_id,snapshot_id) REFERENCES asset_project_snapshots(workspace_id,project_id,profile_id,id)
);
CREATE TABLE asset_project_create_receipts (
 workspace_id uuid NOT NULL,
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 business_key text NOT NULL,
 name text NOT NULL,
 project_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,user_id,business_key),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE FUNCTION keep_profile_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'profile history is immutable';
END $$;
CREATE TRIGGER immutable_profile_versions BEFORE UPDATE OR DELETE ON asset_profile_versions FOR EACH ROW EXECUTE FUNCTION keep_profile_history();
CREATE TRIGGER immutable_profile_files BEFORE UPDATE OR DELETE ON asset_profile_files FOR EACH ROW EXECUTE FUNCTION keep_profile_history();
CREATE TRIGGER immutable_profile_snapshots BEFORE UPDATE OR DELETE ON asset_project_snapshots FOR EACH ROW EXECUTE FUNCTION keep_profile_history();
CREATE INDEX asset_profiles_workspace_created ON asset_profiles(workspace_id,created_at DESC,id DESC);
CREATE FUNCTION prevent_sealed_profile_file_append() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF EXISTS(SELECT 1 FROM asset_profile_versions v JOIN asset_profiles p ON p.id=v.profile_id WHERE v.id=NEW.profile_version_id AND p.current_revision>=v.revision) THEN
  RAISE EXCEPTION 'profile file references are sealed';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER sealed_profile_file_append BEFORE INSERT ON asset_profile_files FOR EACH ROW EXECUTE FUNCTION prevent_sealed_profile_file_append();
CREATE TABLE asset_profile_write_receipts (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 operation text NOT NULL,
 business_key text NOT NULL,
 payload_hash text NOT NULL,
 response jsonb NOT NULL,
 PRIMARY KEY(workspace_id,user_id,operation,business_key)
);
-- Legacy storyboards remain readable. New storyboards referring to an actual
-- project capture its input revision; a confirmation holds only for that revision.
ALTER TABLE creative_storyboards ADD COLUMN project_revision bigint;
CREATE INDEX asset_profile_versions_history ON asset_profile_versions(workspace_id,profile_id,created_at DESC,id DESC);
CREATE INDEX asset_profile_snapshots_history ON asset_project_snapshots(workspace_id,project_id,created_at DESC,id DESC);
