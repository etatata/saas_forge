CREATE TABLE asset_licenses (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 subject_type text NOT NULL,
 subject_id uuid NOT NULL,
 purpose text NOT NULL,
 region text NOT NULL,
 starts_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL CHECK(expires_at>starts_at),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','revoked')),
 evidence_ref text NOT NULL,
 revoked_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX asset_licenses_gate ON asset_licenses(workspace_id,subject_id,status,purpose,region,starts_at,expires_at);
