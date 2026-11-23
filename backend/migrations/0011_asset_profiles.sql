CREATE TABLE asset_profiles (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 kind text NOT NULL CHECK(kind IN ('product','store','brand')),
 name text NOT NULL CHECK(char_length(name) BETWEEN 1 AND 255),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,id)
);
CREATE TABLE asset_profile_versions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 profile_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 data jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,profile_id) REFERENCES asset_profiles(workspace_id,id),
 UNIQUE(profile_id,revision),
 UNIQUE(workspace_id,id)
);
CREATE TABLE asset_project_snapshots (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 project_ref text NOT NULL CHECK(char_length(project_ref) BETWEEN 1 AND 255),
 profile_id uuid NOT NULL,
 profile_version_id uuid NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,profile_id) REFERENCES asset_profiles(workspace_id,id),
 FOREIGN KEY(workspace_id,profile_version_id) REFERENCES asset_profile_versions(workspace_id,id),
 UNIQUE(workspace_id,project_ref,profile_id,profile_version_id)
);
