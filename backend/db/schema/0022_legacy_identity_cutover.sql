-- Finalize the canonical identity cutover only after an immutable snapshot and
-- row-level reconciliation have completed. A blocked reconciliation aborts this
-- migration before any legacy relation is removed.
CREATE TABLE IF NOT EXISTS legacy_identity_cutover_snapshots (
    source_table text PRIMARY KEY,
    captured_at timestamptz NOT NULL DEFAULT now(),
    source_count bigint NOT NULL,
    source_checksum text NOT NULL,
    payload jsonb NOT NULL
);

CREATE TABLE IF NOT EXISTS legacy_identity_cutover_runs (
    source_table text PRIMARY KEY,
    source_count bigint NOT NULL,
    converted_count bigint NOT NULL,
    unresolved_count bigint NOT NULL,
    source_checksum text NOT NULL,
    canonical_checksum text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('absent', 'ready', 'blocked', 'dropped')),
    captured_at timestamptz NOT NULL DEFAULT now(),
    dropped_at timestamptz
);

DO $capture$
DECLARE
    source_name text;
    source_count bigint;
    source_checksum text;
    source_payload jsonb;
BEGIN
    FOREACH source_name IN ARRAY ARRAY[
        'merchant_users',
        'merchant_avatar_versions',
        'merchant_sessions',
        'merchant_challenges',
        'workspace_memberships',
        'registration_invitations',
        'identity_audit'
    ] LOOP
        IF to_regclass(source_name) IS NULL THEN
            INSERT INTO legacy_identity_cutover_runs (
                source_table, source_count, converted_count, unresolved_count,
                source_checksum, status
            ) VALUES (source_name, 0, 0, 0, '', 'absent')
            ON CONFLICT (source_table) DO NOTHING;
            CONTINUE;
        END IF;

        EXECUTE format(
            'SELECT count(*), encode(digest(COALESCE(jsonb_agg(to_jsonb(s) ORDER BY to_jsonb(s)::text), ''[]''::jsonb)::text, ''sha256''), ''hex''), COALESCE(jsonb_agg(to_jsonb(s) ORDER BY to_jsonb(s)::text), ''[]''::jsonb) FROM %I s',
            source_name
        ) INTO source_count, source_checksum, source_payload;

        INSERT INTO legacy_identity_cutover_snapshots (
            source_table, source_count, source_checksum, payload
        ) VALUES (source_name, source_count, source_checksum, source_payload)
        ON CONFLICT (source_table) DO UPDATE SET
            captured_at = now(),
            source_count = EXCLUDED.source_count,
            source_checksum = EXCLUDED.source_checksum,
            payload = EXCLUDED.payload;

        INSERT INTO legacy_identity_cutover_runs (
            source_table, source_count, converted_count, unresolved_count,
            source_checksum, canonical_checksum, status
        ) VALUES (
            source_name,
            source_count,
            CASE WHEN source_name IN ('registration_invitations', 'identity_audit') THEN source_count ELSE 0 END,
            CASE WHEN source_name IN ('registration_invitations', 'identity_audit') THEN 0 ELSE source_count END,
            source_checksum,
            CASE WHEN source_name IN ('registration_invitations', 'identity_audit') THEN source_checksum ELSE '' END,
            CASE WHEN source_name IN ('registration_invitations', 'identity_audit') THEN 'ready' ELSE 'blocked' END
        )
        ON CONFLICT (source_table) DO UPDATE SET
            source_count = EXCLUDED.source_count,
            converted_count = EXCLUDED.converted_count,
            unresolved_count = EXCLUDED.unresolved_count,
            source_checksum = EXCLUDED.source_checksum,
            canonical_checksum = EXCLUDED.canonical_checksum,
            status = EXCLUDED.status,
            captured_at = now(),
            dropped_at = NULL;
    END LOOP;
END
$capture$;

DO $reconcile$
DECLARE
    v_source_count bigint;
    v_converted_count bigint;
    v_unresolved_count bigint;
    v_canonical_checksum text;
    source_name text;
BEGIN
    FOREACH source_name IN ARRAY ARRAY[
        'merchant_users',
        'merchant_avatar_versions',
        'merchant_sessions',
        'merchant_challenges',
        'workspace_memberships'
    ] LOOP
        IF to_regclass(source_name) IS NULL THEN
            CONTINUE;
        END IF;

        IF source_name = 'merchant_users' THEN
            EXECUTE $sql$
                SELECT count(*)
                FROM merchant_users legacy
                JOIN users canonical
                  ON canonical.id = legacy.id
                 AND canonical.email = legacy.email
            $sql$ INTO v_converted_count;
            EXECUTE $sql$
                SELECT encode(digest(COALESCE(jsonb_agg(to_jsonb(canonical) ORDER BY to_jsonb(canonical)::text), '[]'::jsonb)::text, 'sha256'), 'hex')
                FROM users canonical
                JOIN merchant_users legacy ON legacy.id = canonical.id AND legacy.email = canonical.email
            $sql$ INTO v_canonical_checksum;
        ELSIF source_name = 'merchant_avatar_versions' THEN
            EXECUTE $sql$
                SELECT count(*)
                FROM merchant_avatar_versions legacy
                JOIN user_avatar_versions canonical
                  ON canonical.id = legacy.id
                 AND canonical.user_id = legacy.user_id
                 AND canonical.sha256 = legacy.sha256
                 AND canonical.byte_size = legacy.byte_size
            $sql$ INTO v_converted_count;
            EXECUTE $sql$
                SELECT encode(digest(COALESCE(jsonb_agg(to_jsonb(canonical) ORDER BY to_jsonb(canonical)::text), '[]'::jsonb)::text, 'sha256'), 'hex')
                FROM user_avatar_versions canonical
                JOIN merchant_avatar_versions legacy ON legacy.id = canonical.id AND legacy.user_id = canonical.user_id AND legacy.sha256 = canonical.sha256 AND legacy.byte_size = canonical.byte_size
            $sql$ INTO v_canonical_checksum;
        ELSIF source_name = 'merchant_sessions' THEN
            EXECUTE $sql$
                SELECT count(*)
                FROM merchant_sessions legacy
                JOIN sessions canonical
                  ON canonical.token_hash = legacy.token_digest
                 AND canonical.user_id = legacy.user_id
                 AND canonical.security_version = legacy.security_version
                 AND canonical.revoked_at IS NOT NULL
            $sql$ INTO v_converted_count;
            EXECUTE $sql$
                SELECT encode(digest(COALESCE(jsonb_agg(to_jsonb(canonical) ORDER BY to_jsonb(canonical)::text), '[]'::jsonb)::text, 'sha256'), 'hex')
                FROM sessions canonical
                JOIN merchant_sessions legacy ON legacy.token_digest = canonical.token_hash AND legacy.user_id = canonical.user_id AND legacy.security_version = canonical.security_version AND canonical.revoked_at IS NOT NULL
            $sql$ INTO v_canonical_checksum;
        ELSIF source_name = 'merchant_challenges' THEN
            EXECUTE $sql$
                SELECT count(*)
                FROM merchant_challenges legacy
                JOIN auth_tokens canonical
                  ON canonical.token_hash = legacy.token_digest
                 AND canonical.user_id = legacy.user_id
                 AND canonical.kind = legacy.purpose
                 AND canonical.security_version = legacy.security_version
                 AND canonical.consumed_at IS NOT NULL
            $sql$ INTO v_converted_count;
            EXECUTE $sql$
                SELECT encode(digest(COALESCE(jsonb_agg(to_jsonb(canonical) ORDER BY to_jsonb(canonical)::text), '[]'::jsonb)::text, 'sha256'), 'hex')
                FROM auth_tokens canonical
                JOIN merchant_challenges legacy ON legacy.token_digest = canonical.token_hash AND legacy.user_id = canonical.user_id AND legacy.purpose = canonical.kind AND legacy.security_version = canonical.security_version AND canonical.consumed_at IS NOT NULL
            $sql$ INTO v_canonical_checksum;
        ELSE
            EXECUTE $sql$
                SELECT count(*)
                FROM workspace_memberships legacy
                JOIN workspace_members canonical
                  ON canonical.workspace_id = legacy.workspace_id
                 AND canonical.user_id = legacy.user_id
                 AND canonical.role = CASE
                     WHEN legacy.role IN ('owner', 'admin', 'member', 'viewer') THEN legacy.role
                     ELSE 'member'
                 END
            $sql$ INTO v_converted_count;
            EXECUTE $sql$
                SELECT encode(digest(COALESCE(jsonb_agg(to_jsonb(canonical) ORDER BY to_jsonb(canonical)::text), '[]'::jsonb)::text, 'sha256'), 'hex')
                FROM workspace_members canonical
                JOIN workspace_memberships legacy ON legacy.workspace_id = canonical.workspace_id AND legacy.user_id = canonical.user_id AND canonical.role = CASE WHEN legacy.role IN ('owner', 'admin', 'member', 'viewer') THEN legacy.role ELSE 'member' END
            $sql$ INTO v_canonical_checksum;
        END IF;

        SELECT legacy_identity_cutover_runs.source_count INTO v_source_count
        FROM legacy_identity_cutover_runs
        WHERE source_table = source_name
        FOR UPDATE;
        v_unresolved_count := v_source_count - v_converted_count;

        UPDATE legacy_identity_cutover_runs
        SET converted_count = v_converted_count,
            unresolved_count = v_unresolved_count,
            canonical_checksum = COALESCE(v_canonical_checksum, ''),
            status = CASE WHEN v_unresolved_count = 0 THEN 'ready' ELSE 'blocked' END
        WHERE source_table = source_name;

        IF v_unresolved_count > 0 THEN
            IF source_name = 'merchant_users' THEN
                EXECUTE $sql$
                    INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                    SELECT 'merchant_users', md5(to_jsonb(legacy)::text),
                           'canonical_reconciliation_mismatch', to_jsonb(legacy)
                    FROM merchant_users legacy
                    WHERE NOT EXISTS (
                        SELECT 1 FROM users canonical
                        WHERE canonical.id = legacy.id AND canonical.email = legacy.email
                    )
                    ON CONFLICT (source_table, row_digest) DO NOTHING
                $sql$;
            ELSIF source_name = 'merchant_avatar_versions' THEN
                EXECUTE $sql$
                    INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                    SELECT 'merchant_avatar_versions', md5(to_jsonb(legacy)::text),
                           'canonical_reconciliation_mismatch', to_jsonb(legacy)
                    FROM merchant_avatar_versions legacy
                    WHERE NOT EXISTS (
                        SELECT 1 FROM user_avatar_versions canonical
                        WHERE canonical.id = legacy.id
                          AND canonical.user_id = legacy.user_id
                          AND canonical.sha256 = legacy.sha256
                          AND canonical.byte_size = legacy.byte_size
                    )
                    ON CONFLICT (source_table, row_digest) DO NOTHING
                $sql$;
            ELSIF source_name = 'merchant_sessions' THEN
                EXECUTE $sql$
                    INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                    SELECT 'merchant_sessions', md5(to_jsonb(legacy)::text),
                           'canonical_reconciliation_mismatch', to_jsonb(legacy)
                    FROM merchant_sessions legacy
                    WHERE NOT EXISTS (
                        SELECT 1 FROM sessions canonical
                        WHERE canonical.token_hash = legacy.token_digest
                          AND canonical.user_id = legacy.user_id
                          AND canonical.security_version = legacy.security_version
                          AND canonical.revoked_at IS NOT NULL
                    )
                    ON CONFLICT (source_table, row_digest) DO NOTHING
                $sql$;
            ELSIF source_name = 'merchant_challenges' THEN
                EXECUTE $sql$
                    INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                    SELECT 'merchant_challenges', md5(to_jsonb(legacy)::text),
                           'canonical_reconciliation_mismatch', to_jsonb(legacy)
                    FROM merchant_challenges legacy
                    WHERE NOT EXISTS (
                        SELECT 1 FROM auth_tokens canonical
                        WHERE canonical.token_hash = legacy.token_digest
                          AND canonical.user_id = legacy.user_id
                          AND canonical.kind = legacy.purpose
                          AND canonical.security_version = legacy.security_version
                          AND canonical.consumed_at IS NOT NULL
                    )
                    ON CONFLICT (source_table, row_digest) DO NOTHING
                $sql$;
            ELSE
                EXECUTE $sql$
                    INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                    SELECT 'workspace_memberships', md5(to_jsonb(legacy)::text),
                           'canonical_reconciliation_mismatch', to_jsonb(legacy)
                    FROM workspace_memberships legacy
                    WHERE NOT EXISTS (
                        SELECT 1 FROM workspace_members canonical
                        WHERE canonical.workspace_id = legacy.workspace_id
                          AND canonical.user_id = legacy.user_id
                          AND canonical.role = CASE
                              WHEN legacy.role IN ('owner', 'admin', 'member', 'viewer') THEN legacy.role
                              ELSE 'member'
                          END
                    )
                    ON CONFLICT (source_table, row_digest) DO NOTHING
                $sql$;
            END IF;
        END IF;
    END LOOP;

    IF EXISTS (
        SELECT 1 FROM legacy_identity_cutover_runs WHERE status = 'blocked'
    ) THEN
        RAISE EXCEPTION 'legacy identity cutover reconciliation has unresolved rows';
    END IF;
END
$reconcile$;

-- Keep historical invites and audit/mail facts reachable through canonical
-- users before removing the old user relation and its foreign-key targets.
DO $references$
DECLARE
    source_oid oid;
    constraint_row record;
BEGIN
    FOREACH source_oid IN ARRAY ARRAY[
        to_regclass('merchant_users')::oid,
        to_regclass('workspace_memberships')::oid
    ] LOOP
        IF source_oid IS NULL THEN
            CONTINUE;
        END IF;
        FOR constraint_row IN
            SELECT conrelid::regclass AS relation_name, conname
            FROM pg_constraint
            WHERE confrelid = source_oid
        LOOP
            EXECUTE format(
                'ALTER TABLE %s DROP CONSTRAINT %I',
                constraint_row.relation_name,
                constraint_row.conname
            );
        END LOOP;
    END LOOP;

    IF to_regclass('identity_audit') IS NOT NULL
       AND EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = current_schema()
             AND table_name = 'identity_audit'
             AND column_name = 'identity_domain'
       ) THEN
        EXECUTE 'UPDATE identity_audit SET identity_domain = ''user'' WHERE identity_domain = ''merchant''';
    END IF;

    IF to_regclass('identity_login_limits') IS NOT NULL THEN
        EXECUTE 'UPDATE identity_login_limits SET identity_domain = ''user'' WHERE identity_domain = ''merchant''';
    END IF;

    IF to_regclass('identity_mail_outbox') IS NOT NULL THEN
        EXECUTE 'UPDATE identity_mail_outbox SET identity_domain = ''user'' WHERE identity_domain = ''merchant''';
    END IF;

    IF to_regclass('admin_users') IS NOT NULL THEN
        EXECUTE $sql$
            UPDATE admin_users AS a
            SET permissions = permissions.normalized
            FROM (
                SELECT a2.id,
                       COALESCE(
                           jsonb_agg(DISTINCT CASE permission.value
                               WHEN 'merchant.read' THEN 'user.read'
                               WHEN 'merchant.manage' THEN 'user.manage'
                               ELSE permission.value
                           END) FILTER (WHERE permission.value <> ''),
                           '[]'::jsonb
                       ) AS normalized
                FROM admin_users a2
                LEFT JOIN LATERAL jsonb_array_elements_text(
                    CASE WHEN jsonb_typeof(a2.permissions) = 'array' THEN a2.permissions ELSE '[]'::jsonb END
                ) permission(value) ON true
                GROUP BY a2.id
            ) permissions
            WHERE a.id = permissions.id
        $sql$;
    END IF;
END
$references$;

DO $drop$
DECLARE
    relation_name text;
BEGIN
    FOREACH relation_name IN ARRAY ARRAY[
        'merchant_avatar_versions',
        'merchant_sessions',
        'merchant_challenges',
        'workspace_memberships',
        'merchant_users'
    ] LOOP
        IF to_regclass(relation_name) IS NOT NULL THEN
            EXECUTE format('DROP TABLE %I', relation_name);
        END IF;
    END LOOP;

    UPDATE legacy_identity_cutover_runs
    SET status = 'dropped', dropped_at = now()
    WHERE status = 'ready';
END
$drop$;

