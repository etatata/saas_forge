-- System assets are a platform library, not workspace records. The 0013 table
-- only ever held test data and is replaced without migrating rows.
DROP TABLE system_assets;

CREATE TABLE system_asset_files (
 id uuid PRIMARY KEY,
 provider text NOT NULL CHECK(provider='local-development'),
 storage_key text NOT NULL UNIQUE,
 content_type text NOT NULL CHECK(content_type IN ('audio/wav','image/png','image/jpeg')),
 sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
 byte_size bigint NOT NULL CHECK(byte_size>0),
 media jsonb NOT NULL,
 policy_version text NOT NULL,
 created_at timestamptz NOT NULL
);
CREATE TABLE system_assets (
 id uuid PRIMARY KEY,
 name text NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 100),
 kind text NOT NULL CHECK(kind IN ('music','sound_effect','image')),
 file_id uuid NOT NULL UNIQUE REFERENCES system_asset_files(id),
 rights_basis text NOT NULL CHECK(rights_basis IN ('self_owned','synthetic')),
 evidence_ref text NOT NULL CHECK(char_length(btrim(evidence_ref)) BETWEEN 1 AND 255),
 browsable boolean NOT NULL,
 previewable boolean NOT NULL,
 generation_purposes text[] NOT NULL CHECK(generation_purposes <@ ARRAY['marketing']::text[]),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','archived')),
 created_by text NOT NULL,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 archived_at timestamptz,
 archive_reason text,
 archived_by text,
 UNIQUE(id,file_id),
 CHECK((status='active' AND archived_at IS NULL AND archive_reason IS NULL AND archived_by IS NULL)
  OR (status='archived' AND archived_at IS NOT NULL AND archived_by IS NOT NULL AND char_length(btrim(archive_reason)) BETWEEN 1 AND 500))
);
CREATE INDEX system_assets_listing ON system_assets(status,kind,created_at DESC,id DESC);

CREATE TRIGGER immutable_system_asset_files BEFORE UPDATE OR DELETE ON system_asset_files FOR EACH ROW EXECUTE FUNCTION keep_license_history();
-- Only scope flags may change while active; archive is one-way and keeps its record.
CREATE FUNCTION guard_system_asset() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR OLD.status<>'active'
  OR (to_jsonb(NEW)-'browsable'-'previewable'-'generation_purposes'-'status'-'archived_at'-'archive_reason'-'archived_by'-'updated_at')
   IS DISTINCT FROM (to_jsonb(OLD)-'browsable'-'previewable'-'generation_purposes'-'status'-'archived_at'-'archive_reason'-'archived_by'-'updated_at') THEN
  RAISE EXCEPTION 'system asset records are append-only';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guarded_system_assets BEFORE UPDATE OR DELETE ON system_assets FOR EACH ROW EXECUTE FUNCTION guard_system_asset();

CREATE TABLE project_system_asset_refs (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 asset_id uuid NOT NULL,
 file_id uuid NOT NULL,
 purpose text NOT NULL CHECK(purpose='marketing'),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,project_id,asset_id,purpose),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY(asset_id,file_id) REFERENCES system_assets(id,file_id)
);
CREATE TRIGGER immutable_project_system_asset_refs BEFORE UPDATE OR DELETE ON project_system_asset_refs FOR EACH ROW EXECUTE FUNCTION keep_license_history();
