-- Finish the legacy conversion boundary after the initial snapshot migration.
-- The source relations are optional because a clean SaaSForge installation has
-- no historical tables. Every discovered row is either mapped to a canonical
-- relation or retained in legacy_conversion_issues for explicit follow-up.
CREATE TABLE IF NOT EXISTS legacy_conversion_runs (
    source_table text PRIMARY KEY,
    source_count bigint NOT NULL,
    converted_count bigint NOT NULL,
    unresolved_count bigint NOT NULL,
    source_checksum text NOT NULL,
    status text NOT NULL CHECK (status IN ('absent', 'empty', 'converted', 'partial')),
    captured_at timestamptz NOT NULL DEFAULT now(),
    converted_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS legacy_conversion_issues (
    source_table text NOT NULL,
    row_digest text NOT NULL,
    reason text NOT NULL,
    payload jsonb NOT NULL,
    captured_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_table, row_digest)
);

DO $migration$
DECLARE
    source_relation text;
    source_count bigint;
    converted_count bigint;
    unresolved_count bigint;
    source_checksum text;
    source_name text;
BEGIN
    FOREACH source_relation IN ARRAY ARRAY[
        'merchant_users', 'workspace_memberships', 'file_replicas',
        'system_asset_files', 'generation_reserves', 'ai_calls', 'ai_generations',
        'files', 'file_versions', 'upload_sessions'
    ] LOOP
        source_name := source_relation;
        source_count := 0;
        converted_count := 0;
        unresolved_count := 0;
        source_checksum := '';

        IF to_regclass(source_relation) IS NULL THEN
            INSERT INTO legacy_conversion_runs
                (source_table, source_count, converted_count, unresolved_count, source_checksum, status)
            VALUES (source_relation, 0, 0, 0, '', 'absent')
            ON CONFLICT (source_table) DO NOTHING;
            CONTINUE;
        END IF;

        EXECUTE format(
            'SELECT count(*), encode(digest(COALESCE(jsonb_agg(to_jsonb(source_row)), ''[]''::jsonb)::text, ''sha256''), ''hex'') FROM %I AS source_row',
            source_relation
        ) INTO source_count, source_checksum;

        IF source_relation = 'merchant_users' THEN
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM merchant_users AS source_row
                ), valid AS (
                    SELECT row,
                           CASE WHEN row->>'id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'id')::uuid END AS id,
                           lower(trim(row->>'email')) AS email
                    FROM source
                )
                INSERT INTO users (id, email, password_hash, email_verified_at)
                SELECT v.id, v.email, NULLIF(v.row->>'password_hash', ''),
                       CASE WHEN v.row->>'email_verified_at' <> '' THEN (v.row->>'email_verified_at')::timestamptz END
                FROM valid AS v
                WHERE v.id IS NOT NULL AND v.email <> ''
                  AND NOT EXISTS (
                      SELECT 1 FROM users AS conflict
                      WHERE conflict.email = v.email AND conflict.id <> v.id
                  )
                ON CONFLICT (id) DO UPDATE SET
                    email = EXCLUDED.email,
                    password_hash = COALESCE(EXCLUDED.password_hash, users.password_hash),
                    email_verified_at = COALESCE(EXCLUDED.email_verified_at, users.email_verified_at)
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM merchant_users AS source_row
                )
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT 'merchant_users', md5(row::text),
                       CASE
                           WHEN NOT ((row->>'id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$') OR lower(trim(row->>'email')) = '' THEN 'invalid_identity'
                           ELSE 'email_conflict'
                       END,
                       row
                FROM source
                WHERE NOT ((row->>'id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR lower(trim(row->>'email')) = ''
                   OR EXISTS (
                       SELECT 1 FROM users AS conflict
                       WHERE conflict.email = lower(trim(row->>'email'))
                         AND conflict.id::text <> row->>'id'
                   )
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM merchant_users AS source_row
                )
                SELECT count(*) FROM source
                JOIN users AS target ON target.id::text = row->>'id'
                    AND target.email = lower(trim(row->>'email'))
            $sql$ INTO converted_count;

        ELSIF source_relation = 'workspace_memberships' THEN
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM workspace_memberships AS source_row
                ), valid AS (
                    SELECT row,
                           CASE WHEN row->>'workspace_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'workspace_id')::uuid END AS workspace_id,
                           CASE WHEN row->>'user_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'user_id')::uuid END AS user_id,
                           CASE WHEN row->>'role' IN ('owner', 'admin', 'member', 'viewer') THEN row->>'role' ELSE 'member' END AS role
                    FROM source
                )
                INSERT INTO workspace_members (workspace_id, user_id, role)
                SELECT v.workspace_id, v.user_id, v.role
                FROM valid AS v
                WHERE v.workspace_id IS NOT NULL AND v.user_id IS NOT NULL
                  AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = v.workspace_id)
                  AND EXISTS (SELECT 1 FROM users u WHERE u.id = v.user_id)
                ON CONFLICT (workspace_id, user_id) DO UPDATE SET role = EXCLUDED.role
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM workspace_memberships AS source_row
                )
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT 'workspace_memberships', md5(row::text), 'missing_canonical_reference', row
                FROM source
                WHERE NOT ((row->>'workspace_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT ((row->>'user_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id::text = row->>'workspace_id')
                   OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id::text = row->>'user_id')
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM workspace_memberships AS source_row
                )
                SELECT count(*) FROM source
                JOIN workspace_members AS target
                  ON target.workspace_id::text = row->>'workspace_id'
                 AND target.user_id::text = row->>'user_id'
            $sql$ INTO converted_count;

        ELSIF source_relation = 'file_replicas' OR source_relation = 'system_asset_files' THEN
            EXECUTE format($sql$
                INSERT INTO storage_objects (workspace_id, purpose, object_key, version, private)
                SELECT CASE WHEN row->>'workspace_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'workspace_id')::uuid END,
                       CASE WHEN %L = 'file_replicas' THEN 'legacy-file' ELSE 'legacy-system-asset' END,
                       COALESCE(NULLIF(row->>'storage_key', ''), NULLIF(row->>'object_key', '')),
                       COALESCE(NULLIF(row->>'version', ''), 'legacy'), true
                FROM (SELECT to_jsonb(source_row) AS row FROM %I AS source_row) AS source
                WHERE COALESCE(NULLIF(row->>'storage_key', ''), NULLIF(row->>'object_key', '')) IS NOT NULL
                ON CONFLICT (object_key) DO NOTHING
            $sql$, source_relation, source_relation);
            EXECUTE format($sql$
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT %L, md5(row::text), 'missing_storage_key', row
                FROM (SELECT to_jsonb(source_row) AS row FROM %I AS source_row) AS source
                WHERE COALESCE(NULLIF(row->>'storage_key', ''), NULLIF(row->>'object_key', '')) IS NULL
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$, source_relation, source_relation);
            EXECUTE format($sql$
                SELECT count(*) FROM (SELECT to_jsonb(source_row) AS row FROM %I AS source_row) AS source
                WHERE EXISTS (
                    SELECT 1 FROM storage_objects target
                    WHERE target.object_key = COALESCE(NULLIF(row->>'storage_key', ''), NULLIF(row->>'object_key', ''))
                )
            $sql$, source_relation) INTO converted_count;

        ELSIF source_relation = 'generation_reserves' THEN
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM generation_reserves AS source_row
                ), valid AS (
                    SELECT row,
                           CASE WHEN row->>'workspace_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'workspace_id')::uuid END AS workspace_id,
                           CASE WHEN row->>'amount' ~ '^[0-9]+$' AND (row->>'amount')::numeric <= 9223372036854775807 THEN (row->>'amount')::bigint END AS amount,
                           COALESCE(NULLIF(row->>'idempotency_key', ''), NULLIF(row->>'id', '')) AS idempotency_key,
                           CASE WHEN lower(row->>'status') IN ('reserved', 'settled', 'released') THEN lower(row->>'status') ELSE 'reserved' END AS status
                    FROM source
                )
                INSERT INTO credit_reservations (workspace_id, amount, status, idempotency_key)
                SELECT v.workspace_id, v.amount, v.status, v.idempotency_key
                FROM valid AS v
                WHERE v.workspace_id IS NOT NULL AND v.amount > 0 AND v.idempotency_key <> ''
                  AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = v.workspace_id)
                ON CONFLICT (idempotency_key) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM generation_reserves AS source_row
                )
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT 'generation_reserves', md5(row::text), 'invalid_reservation', row
                FROM source
                WHERE NOT ((row->>'workspace_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT ((row->>'amount') ~ '^[0-9]+$')
                   OR CASE WHEN row->>'amount' ~ '^[0-9]+$' THEN (row->>'amount')::numeric <= 0 OR (row->>'amount')::numeric > 9223372036854775807 ELSE TRUE END
                   OR COALESCE(NULLIF(row->>'idempotency_key', ''), NULLIF(row->>'id', '')) IS NULL
                   OR NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id::text = row->>'workspace_id')
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM generation_reserves AS source_row
                )
                SELECT count(*) FROM source
                JOIN credit_reservations AS target
                  ON target.idempotency_key = COALESCE(NULLIF(row->>'idempotency_key', ''), NULLIF(row->>'id', ''))
            $sql$ INTO converted_count;

        ELSIF source_relation = 'ai_calls' THEN
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_calls AS source_row
                ), valid AS (
                    SELECT row,
                           CASE WHEN row->>'id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'id')::uuid END AS id,
                           CASE WHEN row->>'workspace_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'workspace_id')::uuid END AS workspace_id,
                           CASE WHEN row->>'capability_id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'capability_id')::uuid END AS capability_id
                    FROM source
                )
                INSERT INTO ai_runs (id, workspace_id, capability_id, status, input)
                SELECT v.id, v.workspace_id, v.capability_id,
                       COALESCE(NULLIF(v.row->>'status', ''), 'unknown'),
                       COALESCE(v.row->'input', v.row->'request', '{}'::jsonb)
                FROM valid AS v
                WHERE v.id IS NOT NULL AND v.workspace_id IS NOT NULL AND v.capability_id IS NOT NULL
                  AND EXISTS (SELECT 1 FROM workspaces w WHERE w.id = v.workspace_id)
                  AND EXISTS (SELECT 1 FROM ai_capabilities c WHERE c.id = v.capability_id)
                ON CONFLICT (id) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_calls AS source_row
                )
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT 'ai_calls', md5(row::text), 'missing_canonical_reference', row
                FROM source
                WHERE NOT ((row->>'id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT ((row->>'workspace_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT ((row->>'capability_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id::text = row->>'workspace_id')
                   OR NOT EXISTS (SELECT 1 FROM ai_capabilities c WHERE c.id::text = row->>'capability_id')
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_calls AS source_row
                )
                SELECT count(*) FROM source
                JOIN ai_runs AS target ON target.id::text = row->>'id'
            $sql$ INTO converted_count;

        ELSIF source_relation = 'ai_generations' THEN
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_generations AS source_row
                ), valid AS (
                    SELECT row,
                           CASE WHEN row->>'id' ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN (row->>'id')::uuid END AS id,
                           CASE WHEN COALESCE(row->>'run_id', row->>'ai_run_id', row->>'call_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN COALESCE(row->>'run_id', row->>'ai_run_id', row->>'call_id')::uuid END AS run_id
                    FROM source
                )
                INSERT INTO ai_attempts (id, run_id, provider_request_id, status, cost_minor)
                SELECT v.id, v.run_id, NULLIF(COALESCE(v.row->>'provider_request_id', v.row->>'external_id'), ''),
                       COALESCE(NULLIF(v.row->>'status', ''), 'unknown'),
                       CASE WHEN v.row->>'cost_minor' ~ '^[0-9]+$' AND (v.row->>'cost_minor')::numeric <= 9223372036854775807 THEN (v.row->>'cost_minor')::bigint END
                FROM valid AS v
                WHERE v.id IS NOT NULL AND v.run_id IS NOT NULL
                  AND EXISTS (SELECT 1 FROM ai_runs r WHERE r.id = v.run_id)
                ON CONFLICT (id) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_generations AS source_row
                )
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT 'ai_generations', md5(row::text), 'missing_canonical_run', row
                FROM source
                WHERE NOT ((row->>'id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT (COALESCE(row->>'run_id', row->>'ai_run_id', row->>'call_id') ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$')
                   OR NOT EXISTS (
                       SELECT 1 FROM ai_runs r
                       WHERE r.id::text = COALESCE(row->>'run_id', row->>'ai_run_id', row->>'call_id')
                   )
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$;
            EXECUTE $sql$
                WITH source AS (
                    SELECT to_jsonb(source_row) AS row FROM ai_generations AS source_row
                )
                SELECT count(*) FROM source
                JOIN ai_attempts AS target ON target.id::text = row->>'id'
            $sql$ INTO converted_count;

        ELSE
            EXECUTE format($sql$
                INSERT INTO legacy_conversion_issues (source_table, row_digest, reason, payload)
                SELECT %L, md5(row::text), 'manual_mapping_required', row
                FROM (SELECT to_jsonb(source_row) AS row FROM %I AS source_row) AS source
                ON CONFLICT (source_table, row_digest) DO NOTHING
            $sql$, source_relation, source_relation);
        END IF;

        SELECT count(*) INTO unresolved_count
        FROM legacy_conversion_issues
        WHERE legacy_conversion_issues.source_table = source_name;

        INSERT INTO legacy_conversion_runs
            (source_table, source_count, converted_count, unresolved_count, source_checksum, status)
        VALUES (
            source_name, source_count, converted_count, unresolved_count, source_checksum,
            CASE
                WHEN source_count = 0 THEN 'empty'
                WHEN unresolved_count = 0 THEN 'converted'
                ELSE 'partial'
            END
        )
        ON CONFLICT (source_table) DO UPDATE SET
            source_count = EXCLUDED.source_count,
            converted_count = EXCLUDED.converted_count,
            unresolved_count = EXCLUDED.unresolved_count,
            source_checksum = EXCLUDED.source_checksum,
            status = EXCLUDED.status,
            converted_at = now();
    END LOOP;
END
$migration$;
