-- One-time forward conversion for installations that still contain the
-- pre-SaaSForge identity and workspace relations. The migration is additive
-- and idempotent. Legacy tables remain available for a separately managed
-- snapshot until operators retire them.
DO $migration$
BEGIN
    IF to_regclass('merchant_users') IS NOT NULL THEN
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
