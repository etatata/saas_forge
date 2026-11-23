CREATE TABLE catalog_capabilities (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 code text NOT NULL,
 UNIQUE(workspace_id,code)
);
CREATE TABLE catalog_rates (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 code text NOT NULL,
 UNIQUE(workspace_id,code)
);
CREATE TABLE catalog_skills (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 code text NOT NULL,
 display_name text NOT NULL,
 description text NOT NULL,
 workflow text NOT NULL,
 capability_code text NOT NULL,
 rate_code text NOT NULL,
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published','disabled')),
 preview_only boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,code)
);
