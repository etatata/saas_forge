CREATE TABLE asset_characters (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 name text NOT NULL CHECK(char_length(name) BETWEEN 1 AND 100),
 current_revision bigint NOT NULL CHECK(current_revision>0),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id)
);
CREATE TABLE asset_character_versions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 character_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 name text NOT NULL CHECK(char_length(name) BETWEEN 1 AND 100),
 image_file_version_id uuid NOT NULL,
 voice_file_version_id uuid,
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,character_id,revision),
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,character_id) REFERENCES asset_characters(workspace_id,id),
 FOREIGN KEY(workspace_id,image_file_version_id) REFERENCES file_versions(workspace_id,id),
 FOREIGN KEY(workspace_id,voice_file_version_id) REFERENCES file_versions(workspace_id,id)
);
CREATE INDEX asset_characters_workspace_created ON asset_characters(workspace_id,created_at DESC,id DESC);

-- Licenses predating rights basis and scope stay readable but never pass a check.
ALTER TABLE asset_licenses ADD COLUMN rights_basis text CHECK(rights_basis IN ('self_owned','synthetic'));
ALTER TABLE asset_licenses ADD COLUMN scope text CHECK(scope='workspace');
ALTER TABLE asset_licenses ADD COLUMN created_by uuid REFERENCES merchant_users(id);
ALTER TABLE asset_licenses ADD COLUMN revoked_by uuid REFERENCES merchant_users(id);
ALTER TABLE asset_licenses ADD CONSTRAINT asset_license_identity UNIQUE(workspace_id,id);
CREATE FUNCTION guard_asset_license() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR OLD.status<>'active' OR NEW.status<>'revoked'
  OR (to_jsonb(NEW)-'status'-'revoked_at'-'revoked_by') IS DISTINCT FROM (to_jsonb(OLD)-'status'-'revoked_at'-'revoked_by') THEN
  RAISE EXCEPTION 'license records are append-only';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guarded_asset_licenses BEFORE UPDATE OR DELETE ON asset_licenses FOR EACH ROW EXECUTE FUNCTION guard_asset_license();

CREATE TABLE asset_license_derivations (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 child_type text NOT NULL CHECK(child_type='file'),
 child_id uuid NOT NULL,
 parent_type text NOT NULL CHECK(parent_type IN ('character','voice','file')),
 parent_id uuid NOT NULL,
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,child_type,child_id,parent_type,parent_id),
 CHECK(NOT(child_type=parent_type AND child_id=parent_id))
);
CREATE INDEX asset_license_derivations_parent ON asset_license_derivations(workspace_id,parent_type,parent_id);

CREATE TABLE project_license_requirements (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 subject_type text NOT NULL CHECK(subject_type IN ('character','voice','file')),
 subject_id uuid NOT NULL,
 purpose text NOT NULL CHECK(purpose='marketing'),
 region text NOT NULL CHECK(region ~ '^[A-Z]{2}$'),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,project_id,subject_type,subject_id,purpose,region),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE TABLE project_license_checks (
 id uuid PRIMARY KEY,
 seq bigint GENERATED ALWAYS AS IDENTITY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 project_revision bigint NOT NULL CHECK(project_revision>=0),
 requirements_digest text NOT NULL CHECK(requirements_digest ~ '^[0-9a-f]{64}$'),
 passed boolean NOT NULL,
 items jsonb NOT NULL,
 checked_by uuid NOT NULL REFERENCES merchant_users(id),
 checked_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE INDEX project_license_checks_latest ON project_license_checks(workspace_id,project_id,seq DESC);
CREATE TABLE project_license_confirmations (
 workspace_id uuid NOT NULL,
 check_id uuid NOT NULL,
 confirmed_by uuid NOT NULL REFERENCES merchant_users(id),
 confirmed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,check_id),
 FOREIGN KEY(workspace_id,check_id) REFERENCES project_license_checks(workspace_id,id)
);
CREATE FUNCTION keep_license_history() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'license history is immutable';
END $$;
CREATE TRIGGER immutable_character_versions BEFORE UPDATE OR DELETE ON asset_character_versions FOR EACH ROW EXECUTE FUNCTION keep_license_history();
CREATE TRIGGER immutable_license_derivations BEFORE UPDATE OR DELETE ON asset_license_derivations FOR EACH ROW EXECUTE FUNCTION keep_license_history();
CREATE TRIGGER immutable_project_license_checks BEFORE UPDATE OR DELETE ON project_license_checks FOR EACH ROW EXECUTE FUNCTION keep_license_history();
CREATE TRIGGER immutable_project_license_confirmations BEFORE UPDATE OR DELETE ON project_license_confirmations FOR EACH ROW EXECUTE FUNCTION keep_license_history();
