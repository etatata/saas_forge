CREATE TABLE IF NOT EXISTS platform_config_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace IN ('storage', 'mail', 'oauth', 'platform')),
    revision bigint NOT NULL CHECK (revision > 0),
    schema_version integer NOT NULL CHECK (schema_version > 0),
    state text NOT NULL CHECK (state IN ('draft', 'published', 'rolled_back')),
    payload jsonb NOT NULL,
    secret_refs jsonb NOT NULL DEFAULT '{}',
    actor_id uuid,
    reason text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    UNIQUE (namespace, revision),
    UNIQUE (namespace, state, idempotency_key)
);

CREATE TABLE IF NOT EXISTS platform_config_current (
    namespace text PRIMARY KEY CHECK (namespace IN ('storage', 'mail', 'oauth', 'platform')),
    revision bigint NOT NULL,
    version_id uuid NOT NULL REFERENCES platform_config_versions(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform_config_probes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace IN ('storage', 'mail', 'oauth', 'platform')),
    revision bigint NOT NULL,
    status text NOT NULL CHECK (status IN ('passed', 'failed')),
    summary jsonb NOT NULL DEFAULT '{}',
    error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, revision)
);

CREATE TABLE IF NOT EXISTS platform_config_audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace IN ('storage', 'mail', 'oauth', 'platform')),
    revision bigint,
    actor_id uuid,
    action text NOT NULL,
    reason text NOT NULL DEFAULT '',
    result text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    idempotency_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (namespace, action, idempotency_key)
);

CREATE INDEX IF NOT EXISTS idx_platform_config_versions_history
    ON platform_config_versions (namespace, revision DESC);
CREATE INDEX IF NOT EXISTS idx_platform_config_audit_events_created
    ON platform_config_audit_events (namespace, created_at DESC);
