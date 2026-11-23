ALTER TABLE workspaces ADD CONSTRAINT workspace_name_bounds
 CHECK(char_length(name) BETWEEN 1 AND 80 AND name !~ '[[:cntrl:]]');
CREATE TABLE workspace_create_requests (
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 idempotency_key text NOT NULL CHECK(length(idempotency_key) BETWEEN 1 AND 128),
 name_hash text NOT NULL,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 original_name text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,idempotency_key)
);
