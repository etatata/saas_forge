-- Preserve the original object_key (including legacy physical keys) and all referencing IDs.
ALTER TABLE storage_objects
    ADD COLUMN IF NOT EXISTS logical_key text,
    ADD COLUMN IF NOT EXISTS content_sha256 text CHECK (content_sha256 ~ '^[a-f0-9]{64}$'),
    ADD COLUMN IF NOT EXISTS content_bytes bigint CHECK (content_bytes >= 0),
    ADD COLUMN IF NOT EXISTS content_type text,
    ADD COLUMN IF NOT EXISTS display_name text,
    ADD COLUMN IF NOT EXISTS deleted_at timestamptz;

WITH active_target AS (
    SELECT c.payload->>'provider' AS provider, c.payload->>'bucket' AS bucket,
           rtrim(c.payload->>'prefix','/') || '/' AS prefix
    FROM platform_config_current current
    JOIN platform_config_versions c ON c.id=current.version_id AND c.namespace=current.namespace
    WHERE current.namespace='storage' AND nullif(c.payload->>'prefix','') IS NOT NULL
), candidates AS (
    SELECT o.id, o.workspace_id, o.logical_key, p.sha256, p.byte_size,
        CASE WHEN starts_with(o.object_key,'workspaces/' || o.workspace_id || '/') THEN o.object_key
             WHEN p.placement_status='known' AND p.object_key=o.object_key
               AND t.provider=p.provider AND t.bucket=p.bucket AND starts_with(o.object_key,t.prefix)
             THEN substr(o.object_key,length(t.prefix)+1) END AS candidate
    FROM storage_objects o
    LEFT JOIN storage_object_placements p ON p.storage_object_id=o.id AND p.placement_status='known'
                                         AND p.object_key=o.object_key
    LEFT JOIN active_target t ON true
), ranked AS (
    SELECT *,count(*) OVER (PARTITION BY coalesce(logical_key,candidate)) AS matches
    FROM candidates
)
UPDATE storage_objects o
SET logical_key=r.candidate,
    content_sha256=CASE WHEN r.sha256 ~ '^[a-f0-9]{64}$' THEN r.sha256 END,
    content_bytes=CASE WHEN r.sha256 ~ '^[a-f0-9]{64}$' THEN r.byte_size END
FROM ranked r
WHERE o.id=r.id AND o.logical_key IS NULL AND r.matches=1
  AND starts_with(r.candidate,'workspaces/' || r.workspace_id || '/')
  AND r.candidate ~ '^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$'
  AND r.candidate !~ '(^|/)[.]{1,2}(/|$)';

CREATE UNIQUE INDEX IF NOT EXISTS storage_objects_logical_key_uq
    ON storage_objects(logical_key) WHERE logical_key IS NOT NULL;
