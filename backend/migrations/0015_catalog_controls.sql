ALTER TABLE catalog_skills ADD CONSTRAINT catalog_skills_workspace_id_id_unique UNIQUE(workspace_id,id);

CREATE TABLE catalog_verifications (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 skill_id uuid NOT NULL,
 account_ref text NOT NULL,
 region text NOT NULL,
 evidence_ref text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,skill_id) REFERENCES catalog_skills(workspace_id,id)
);
CREATE TABLE catalog_skill_controls (
 skill_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 status text NOT NULL CHECK(status IN ('active','stopped')),
 reason text NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,skill_id) REFERENCES catalog_skills(workspace_id,id)
);
