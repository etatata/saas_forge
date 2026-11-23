CREATE TABLE system_assets (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 version_id uuid NOT NULL,
 kind text NOT NULL,
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','archived')),
 previewable boolean NOT NULL DEFAULT false,
 reuse_allowed boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,version_id) REFERENCES file_versions(workspace_id,id),
 UNIQUE(workspace_id,version_id,kind)
);
