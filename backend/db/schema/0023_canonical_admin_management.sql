-- Canonical fields used by the Admin user/workspace management surface.
-- Restrictions are durable workspace facts so every user-facing operation can
-- enforce the same gate without consulting an Admin-only compatibility view.
ALTER TABLE workspaces
    ADD COLUMN IF NOT EXISTS restricted_at timestamptz,
    ADD COLUMN IF NOT EXISTS restriction_reason text,
    ADD COLUMN IF NOT EXISTS restricted_by uuid REFERENCES admin_users(id);

ALTER TABLE audit_events
    ADD COLUMN IF NOT EXISTS admin_actor_id uuid REFERENCES admin_users(id);

CREATE INDEX IF NOT EXISTS idx_workspaces_restricted
    ON workspaces (restricted_at)
    WHERE restricted_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_audit_events_admin_actor
    ON audit_events (admin_actor_id, created_at DESC)
    WHERE admin_actor_id IS NOT NULL;
