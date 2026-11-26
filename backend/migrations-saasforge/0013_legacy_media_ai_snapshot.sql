DO $migration$
DECLARE
    source_table text;
BEGIN
    FOREACH source_table IN ARRAY ARRAY[
        'files', 'file_versions', 'file_replicas', 'upload_sessions',
        'system_asset_files', 'ai_calls', 'generation_reserves', 'ai_generations'
    ] LOOP
        IF to_regclass(source_table) IS NOT NULL THEN
            EXECUTE format(
                'INSERT INTO legacy_conversion_snapshots (source_table, row_count, payload)
                 SELECT %L, count(*), COALESCE(jsonb_agg(to_jsonb(source_row)), ''[]''::jsonb)
                 FROM %I AS source_row',
                source_table, source_table
            );
        END IF;
    END LOOP;

    IF to_regclass('file_replicas') IS NOT NULL
       AND EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = current_schema() AND table_name = 'file_replicas' AND column_name = 'workspace_id'
       )
       AND EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = current_schema() AND table_name = 'file_replicas' AND column_name = 'storage_key'
       ) THEN
        EXECUTE $sql$
            INSERT INTO storage_objects (workspace_id, purpose, object_key, version, private)
            SELECT workspace_id, 'legacy-file', storage_key, 'legacy', true
            FROM file_replicas
            WHERE storage_key IS NOT NULL
            ON CONFLICT (object_key) DO NOTHING
        $sql$;
    END IF;
END
$migration$;
