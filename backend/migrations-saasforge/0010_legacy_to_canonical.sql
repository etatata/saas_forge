-- One-time forward conversion for installations that still contain the
-- pre-SaaSForge identity and workspace relations. The migration is additive
-- and idempotent. Legacy tables remain available for a separately managed
-- snapshot until operators retire them.
CREATE TABLE IF NOT EXISTS legacy_conversion_snapshots (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_table text NOT NULL,
    captured_at timestamptz NOT NULL DEFAULT now(),
    row_count bigint NOT NULL,
    payload jsonb NOT NULL
);

DO $migration$
BEGIN
    IF to_regclass('merchant_users') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO legacy_conversion_snapshots (source_table, row_count, payload)
            SELECT 'merchant_users', count(*), COALESCE(jsonb_agg(to_jsonb(source_row)), '[]'::jsonb)
            FROM merchant_users AS source_row
        $sql$;
        EXECUTE $sql$
            INSERT INTO users (id, email, password_hash, email_verified_at)
            SELECT id, email, password_hash, email_verified_at
            FROM merchant_users
            ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email,
                password_hash = COALESCE(EXCLUDED.password_hash, users.password_hash),
                email_verified_at = COALESCE(EXCLUDED.email_verified_at, users.email_verified_at)
        $sql$;
    END IF;

    IF to_regclass('workspace_memberships') IS NOT NULL THEN
        EXECUTE $sql$
            INSERT INTO legacy_conversion_snapshots (source_table, row_count, payload)
            SELECT 'workspace_memberships', count(*), COALESCE(jsonb_agg(to_jsonb(source_row)), '[]'::jsonb)
            FROM workspace_memberships AS source_row
        $sql$;
        EXECUTE $sql$
            INSERT INTO workspace_members (workspace_id, user_id, role)
            SELECT workspace_id, user_id, CASE
                WHEN role IN ('owner', 'admin', 'member', 'viewer') THEN role
                ELSE 'member'
            END
            FROM workspace_memberships
            ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = EXCLUDED.role
        $sql$;
    END IF;
END
$migration$;
