-- Extend the canonical identity relations with the profile and security facts
-- carried by the pre-SaaSForge identity tables. The migration is additive so
-- clean installs and installations with legacy relations can converge on the
-- same schema.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'active',
    ADD COLUMN IF NOT EXISTS security_version bigint NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS ui_locale text NOT NULL DEFAULT 'zh-CN',
    ADD COLUMN IF NOT EXISTS profile_revision bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS default_workspace_id uuid,
    ADD COLUMN IF NOT EXISTS avatar_version uuid;

ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS security_version bigint NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS reauthenticated_at timestamptz;

ALTER TABLE auth_tokens
    ADD COLUMN IF NOT EXISTS security_version bigint NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS delivered_at timestamptz,
    ADD COLUMN IF NOT EXISTS delivery_failed boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS user_avatar_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sha256 text NOT NULL CHECK (length(sha256) = 64),
    byte_size bigint NOT NULL CHECK (byte_size > 0 AND byte_size <= 1048576),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, id)
);

CREATE INDEX IF NOT EXISTS idx_user_avatar_versions_user_created
    ON user_avatar_versions (user_id, created_at DESC);

-- Preserve profile and account-security facts when the source relation still
-- exists. JSONB extraction keeps this migration compatible with legacy
-- installations whose merchant_users table predates one or more fields.
DO $migration$
BEGIN
    IF to_regclass('merchant_users') IS NOT NULL THEN
        EXECUTE $sql$
            WITH source AS (
                SELECT to_jsonb(source_row) AS row
                FROM merchant_users AS source_row
            )
            UPDATE users AS target
            SET status = CASE
                    WHEN source.row->>'status' IN ('active', 'disabled')
                        THEN source.row->>'status'
                    ELSE target.status
                END,
                security_version = CASE
                    WHEN source.row->>'security_version' ~ '^[0-9]+$'
                        THEN GREATEST((source.row->>'security_version')::bigint, 1)
                    ELSE target.security_version
                END,
                nickname = COALESCE(NULLIF(source.row->>'nickname', ''), target.nickname),
                ui_locale = CASE
                    WHEN source.row->>'ui_locale' IN ('zh-CN', 'en')
                        THEN source.row->>'ui_locale'
                    ELSE target.ui_locale
                END,
                profile_revision = CASE
                    WHEN source.row->>'profile_revision' ~ '^[0-9]+$'
                        THEN GREATEST((source.row->>'profile_revision')::bigint, 0)
                    ELSE target.profile_revision
                END,
                default_workspace_id = CASE
                    WHEN source.row->>'default_workspace_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'
                         AND EXISTS (
                             SELECT 1
                             FROM workspaces
                             WHERE id::text = source.row->>'default_workspace_id'
                         )
                        THEN (source.row->>'default_workspace_id')::uuid
                    ELSE target.default_workspace_id
                END,
                avatar_version = CASE
                    WHEN source.row->>'avatar_version' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'
                        THEN (source.row->>'avatar_version')::uuid
                    ELSE target.avatar_version
                END
            FROM source
            WHERE target.id::text = source.row->>'id'
        $sql$;
    END IF;

    IF to_regclass('merchant_avatar_versions') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO user_avatar_versions (id, user_id, sha256, byte_size, created_at)
            SELECT source.id, source.user_id, source.sha256, source.byte_size, source.created_at
            FROM merchant_avatar_versions AS source
            JOIN users AS target ON target.id = source.user_id
            WHERE length(source.sha256) = 64
              AND source.byte_size > 0
              AND source.byte_size <= 1048576
            ON CONFLICT (id) DO UPDATE SET
                user_id = EXCLUDED.user_id,
                sha256 = EXCLUDED.sha256,
                byte_size = EXCLUDED.byte_size,
                created_at = EXCLUDED.created_at
        $sql$;
    END IF;

    IF to_regclass('merchant_sessions') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO sessions (
                user_id, token_hash, security_version, created_at,
                expires_at, revoked_at, reauthenticated_at
            )
            SELECT source.user_id, source.token_digest, source.security_version,
                   source.created_at, source.expires_at, source.revoked_at,
                   source.reauthenticated_at
            FROM merchant_sessions AS source
            JOIN users AS target ON target.id = source.user_id
            WHERE length(source.token_digest) = 64
            ON CONFLICT (token_hash) DO UPDATE SET
                user_id = EXCLUDED.user_id,
                security_version = EXCLUDED.security_version,
                created_at = EXCLUDED.created_at,
                expires_at = EXCLUDED.expires_at,
                revoked_at = EXCLUDED.revoked_at,
                reauthenticated_at = EXCLUDED.reauthenticated_at
        $sql$;
    END IF;

    IF to_regclass('merchant_challenges') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO auth_tokens (
                user_id, email, kind, token_hash, security_version,
                expires_at, consumed_at, created_at, delivered_at, delivery_failed
            )
            SELECT source.user_id, target.email, source.purpose,
                   source.token_digest, source.security_version, source.expires_at,
                   source.consumed_at, source.created_at, source.delivered_at,
                   source.delivery_failed
            FROM merchant_challenges AS source
            JOIN users AS target ON target.id = source.user_id
            WHERE source.purpose IN ('verify_email', 'reset_password')
              AND length(source.token_digest) = 64
            ON CONFLICT (token_hash) DO UPDATE SET
                user_id = EXCLUDED.user_id,
                email = EXCLUDED.email,
                kind = EXCLUDED.kind,
                security_version = EXCLUDED.security_version,
                expires_at = EXCLUDED.expires_at,
                consumed_at = EXCLUDED.consumed_at,
                created_at = EXCLUDED.created_at,
                delivered_at = EXCLUDED.delivered_at,
                delivery_failed = EXCLUDED.delivery_failed
        $sql$;
    END IF;
END
$migration$;

-- Account changes invalidate sessions and outstanding auth tokens through the
-- same monotonic security version used by the identity use cases.
CREATE OR REPLACE FUNCTION users_bump_security_version()
RETURNS trigger
LANGUAGE plpgsql
AS $function$
BEGIN
    IF NEW.status IS DISTINCT FROM OLD.status
       OR NEW.email IS DISTINCT FROM OLD.email
       OR NEW.password_hash IS DISTINCT FROM OLD.password_hash THEN
        NEW.security_version := GREATEST(NEW.security_version, OLD.security_version + 1);
    END IF;
    RETURN NEW;
END
$function$;

DROP TRIGGER IF EXISTS users_security_version ON users;

CREATE TRIGGER users_security_version
BEFORE UPDATE ON users
FOR EACH ROW
EXECUTE FUNCTION users_bump_security_version();
