CREATE TABLE asset_folders (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 name text NOT NULL CHECK(length(btrim(name)) BETWEEN 1 AND 80),
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 revision bigint NOT NULL DEFAULT 0 CHECK(revision >= 0),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,name)
);
ALTER TABLE file_versions ADD COLUMN folder_id uuid;
ALTER TABLE file_versions ADD COLUMN organization_revision bigint NOT NULL DEFAULT 0 CHECK(organization_revision >= 0);
ALTER TABLE file_versions ADD CONSTRAINT file_versions_folder_fk FOREIGN KEY(workspace_id,folder_id) REFERENCES asset_folders(workspace_id,id);
CREATE INDEX file_versions_folder_idx ON file_versions(workspace_id,folder_id);
CREATE TABLE asset_organizations (
 workspace_id uuid NOT NULL,
 version_id uuid NOT NULL,
 folder_id uuid,
 revision bigint NOT NULL DEFAULT 0 CHECK(revision >= 0),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,version_id),
 FOREIGN KEY(workspace_id,version_id) REFERENCES file_versions(workspace_id,id),
 FOREIGN KEY(workspace_id,folder_id) REFERENCES asset_folders(workspace_id,id)
);
