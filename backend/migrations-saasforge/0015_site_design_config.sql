CREATE TABLE IF NOT EXISTS site_design_configs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment text NOT NULL,
    scope_type text NOT NULL CHECK (scope_type IN ('global', 'workspace')),
    scope_id text NOT NULL,
    locale text NOT NULL CHECK (locale IN ('zh-CN', 'en-US')),
    theme_key text NOT NULL,
    template_key text NOT NULL,
    status text NOT NULL CHECK (status IN ('draft', 'pending_validation', 'published', 'revoked', 'rolled_back')),
    version bigint NOT NULL CHECK (version > 0),
    effective_at timestamptz,
    actor_id uuid,
    reason text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL,
    preview_revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (environment, scope_type, scope_id, locale, version),
    UNIQUE (environment, scope_type, scope_id, locale, idempotency_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_site_design_configs_published
    ON site_design_configs (environment, scope_type, scope_id, locale)
    WHERE status = 'published';

CREATE TABLE IF NOT EXISTS site_design_audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    config_id uuid REFERENCES site_design_configs(id) ON DELETE SET NULL,
    actor_id uuid,
    environment text NOT NULL,
    scope_type text NOT NULL,
    scope_id text NOT NULL,
    locale text NOT NULL,
    action text NOT NULL,
    theme_key text,
    template_key text,
    version bigint,
    reason text NOT NULL DEFAULT '',
    result text NOT NULL,
    idempotency_key text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (environment, scope_type, scope_id, locale, action, idempotency_key)
);
