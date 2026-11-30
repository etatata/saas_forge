CREATE TABLE IF NOT EXISTS project_file_uploads (
    id uuid PRIMARY KEY, file_id uuid NOT NULL UNIQUE,
    workspace_id uuid NOT NULL REFERENCES workspaces(id), user_id uuid NOT NULL REFERENCES users(id),
    request_key text NOT NULL, name text NOT NULL, content_type text NOT NULL,
    expected_bytes bigint NOT NULL CHECK (expected_bytes > 0),
    expected_sha256 text NOT NULL CHECK (expected_sha256 ~ '^[a-f0-9]{64}$'),
    mode text NOT NULL CHECK (mode IN ('single','multipart')),
    state text NOT NULL CHECK (state IN ('uploading','processing','ready','rejected','cancelled')),
    gate_operation_id uuid, storage_revision bigint NOT NULL CHECK (storage_revision >= 0),
    provider_upload_id text NOT NULL DEFAULT '', parts jsonb NOT NULL DEFAULT '[]',
    expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,user_id,request_key)
);
CREATE INDEX IF NOT EXISTS project_file_uploads_work_idx ON project_file_uploads(state,expires_at)
WHERE gate_operation_id IS NOT NULL;
