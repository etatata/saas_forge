CREATE TABLE files (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 name text NOT NULL,
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id)
);
CREATE TABLE file_versions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 file_id uuid NOT NULL,
 state text NOT NULL CHECK(state IN ('pending','validating','ready','rejected')),
 sha256 text CHECK(sha256 IS NULL OR sha256~'^[0-9a-f]{64}$'),
 byte_size bigint CHECK(byte_size IS NULL OR (byte_size>0 AND byte_size<=33554432)),
 media jsonb,
 policy_version text NOT NULL CHECK(policy_version='dev-media-v1'),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,file_id,id),
 FOREIGN KEY(workspace_id,file_id) REFERENCES files(workspace_id,id),
 CHECK(state<>'ready' OR (sha256 IS NOT NULL AND byte_size IS NOT NULL AND media IS NOT NULL))
);
CREATE TABLE file_replicas (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 version_id uuid NOT NULL,
 provider text NOT NULL CHECK(provider='local-development'),
 storage_key text NOT NULL UNIQUE,
 sha256 text NOT NULL CHECK(sha256~'^[0-9a-f]{64}$'),
 byte_size bigint NOT NULL CHECK(byte_size>0 AND byte_size<=33554432),
 state text NOT NULL CHECK(state='ready'),
 created_at timestamptz NOT NULL,
 FOREIGN KEY(workspace_id,version_id) REFERENCES file_versions(workspace_id,id),
 UNIQUE(workspace_id,version_id,provider)
);
CREATE TABLE upload_sessions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 file_id uuid NOT NULL,
 version_id uuid NOT NULL,
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 idempotency_key text NOT NULL,
 payload_hash text NOT NULL,
 content_type text NOT NULL CHECK(content_type IN ('image/png','image/jpeg','audio/wav','video/mp4')),
 rights_basis text NOT NULL CHECK(rights_basis IN ('self_owned','synthetic')),
 expected_sha256 text NOT NULL CHECK(expected_sha256~'^[0-9a-f]{64}$'),
 expected_bytes bigint NOT NULL CHECK(expected_bytes>0 AND expected_bytes<=33554432),
 state text NOT NULL CHECK(state IN ('awaiting_upload','uploaded','validating','ready','rejected')),
 staging_key text,
 validation_token uuid,
 lease_until timestamptz,
 failure_code text,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL,
 FOREIGN KEY(workspace_id,file_id,version_id) REFERENCES file_versions(workspace_id,file_id,id),
 UNIQUE(workspace_id,user_id,idempotency_key),
 CHECK((state='validating')=(validation_token IS NOT NULL AND lease_until IS NOT NULL)),
 CHECK(state='awaiting_upload' OR staging_key IS NOT NULL)
);
ALTER TABLE upload_sessions ADD CONSTRAINT upload_version_once UNIQUE(version_id);
CREATE FUNCTION preserve_ready_file_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.state IN ('ready','rejected') AND NEW IS DISTINCT FROM OLD THEN
  RAISE EXCEPTION 'published file version is immutable';
 END IF;
 RETURN NEW;
END
$$;
CREATE TRIGGER immutable_file_version BEFORE UPDATE ON file_versions FOR EACH ROW EXECUTE FUNCTION preserve_ready_file_version();
CREATE FUNCTION preserve_ready_file_replica() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'published file replica is immutable'; END IF;
 RETURN NEW;
END
$$;
CREATE TRIGGER immutable_file_replica BEFORE UPDATE ON file_replicas FOR EACH ROW EXECUTE FUNCTION preserve_ready_file_replica();
