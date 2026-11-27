CREATE TABLE IF NOT EXISTS storage_object_placements (
    storage_object_id uuid PRIMARY KEY REFERENCES storage_objects(id) ON DELETE CASCADE,
    placement_status text NOT NULL CHECK (placement_status IN ('known', 'unknown', 'unavailable')),
    provider text,
    backend_id text,
    bucket text,
    region text,
    object_key text,
    sha256 text,
    byte_size bigint CHECK (byte_size IS NULL OR byte_size >= 0),
    routing_version bigint,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CHECK (placement_status = 'unknown' OR (provider IS NOT NULL AND backend_id IS NOT NULL AND bucket IS NOT NULL AND object_key IS NOT NULL AND sha256 IS NOT NULL AND byte_size IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS idx_storage_object_placements_backend
    ON storage_object_placements (backend_id, placement_status);

INSERT INTO storage_object_placements (storage_object_id, placement_status, object_key, recorded_at)
SELECT id, 'unknown', object_key, created_at
FROM storage_objects
ON CONFLICT (storage_object_id) DO NOTHING;
