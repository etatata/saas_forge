ALTER TABLE workspaces ADD COLUMN revision bigint NOT NULL DEFAULT 0 CHECK(revision >= 0);
CREATE TABLE workspace_memberships (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 role text NOT NULL CHECK(role IN ('owner','admin','member')),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,user_id)
);
CREATE INDEX workspace_memberships_user_idx ON workspace_memberships(user_id,workspace_id);
ALTER TABLE merchant_users ADD COLUMN default_workspace_id uuid;
ALTER TABLE merchant_users ADD CONSTRAINT merchant_default_membership_fk
 FOREIGN KEY(default_workspace_id,id) REFERENCES workspace_memberships(workspace_id,user_id)
 DEFERRABLE INITIALLY DEFERRED;
