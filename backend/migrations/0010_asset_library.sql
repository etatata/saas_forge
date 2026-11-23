CREATE TABLE asset_tags (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 version_id uuid NOT NULL,
 tag text NOT NULL CHECK(tag ~ '^[^[:cntrl:]]{1,64}$'),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,version_id) REFERENCES file_versions(workspace_id,id),
 UNIQUE(workspace_id,version_id,tag)
);
CREATE TABLE asset_purpose_selections (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 version_id uuid NOT NULL,
 purpose text NOT NULL CHECK(purpose ~ '^[a-z][a-z0-9_-]{0,63}$'),
 selected_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,version_id) REFERENCES file_versions(workspace_id,id),
 UNIQUE(version_id,purpose)
);
